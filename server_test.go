package main

import (
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/branded-consignment-tracking-link/internal/track"
)

type fixture struct {
	office, public *httptest.Server
	dataFile       string
	now            time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{dataFile: filepath.Join(t.TempDir(), "book-data.json"),
		now: time.Date(2026, time.December, 8, 10, 0, 0, 0, track.India.Zone())}
	store, err := OpenStore(f.dataFile)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	app, err := NewApp(store, ui, tplFiles, func() time.Time { return f.now })
	if err != nil {
		t.Fatal(err)
	}
	f.office = httptest.NewServer(app.OfficeHandler())
	f.public = httptest.NewServer(app.PublicHandler())
	t.Cleanup(func() { f.office.Close(); f.public.Close() })
	return f
}

func call(t *testing.T, method, url, contentType, body string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

const booking = `{"origin":"Surat","destination":"Pune","goods":"Cotton rolls","packages":40,
 "consignor":{"name":"Shree Textiles","phone":"9825012345","taxId":"24ABCDE1234F1Z5"},
 "consignee":{"name":"Ramesh Kumar","phone":"9822012345"},
 "vehicle":"GJ05AB1234","driverPhone":"9000011111","taxPayer":"consignee","distanceKm":420}`

func bookVia(t *testing.T, f *fixture) detailResponse {
	t.Helper()
	code, body := call(t, "POST", f.office.URL+"/api/consignments", "application/json", booking)
	if code != 200 {
		t.Fatalf("book: %d %s", code, body)
	}
	var d detailResponse
	if err := json.Unmarshal([]byte(body), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestBookThenTrackPublicly(t *testing.T) {
	f := newFixture(t)
	code, _ := call(t, "PUT", f.office.URL+"/api/settings", "application/json",
		`{"businessName":"Shivam Roadlines","accent":"#b45309","market":"IN","prefix":"LR","series":"fy","publicBase":"https://track.example.in","kmPerDay":300,"staleHours":24,"phone":"+91 98450 00000","whatsApp":"9845000000","tagline":""}`)
	if code != 200 {
		t.Fatalf("settings: %d", code)
	}
	d := bookVia(t, f)
	c := d.Consignment
	if c.Number != "LR/2026-27/0001" || !strings.HasPrefix(d.TrackingURL, "https://track.example.in/t/") || !strings.Contains(d.CustomerWA, "wa.me/919822012345") {
		t.Fatalf("detail: %+v", d)
	}

	code, page := call(t, "GET", f.public.URL+"/t/"+c.PublicToken, "", "")
	if code != 200 || !strings.Contains(page, "<title>Track LR/2026-27/0001 · Shivam Roadlines</title>") || !strings.Contains(page, "Ramesh K.") {
		t.Fatalf("track page: %d %s", code, page)
	}
	for _, secret := range []string{"Kumar", "9822012345", "24ABCDE1234F1Z5", c.UpdateToken, "9000011111"} {
		if strings.Contains(page, secret) {
			t.Errorf("tracking page leaks %q", secret)
		}
	}
	if !strings.Contains(page, `href="tel:&#43;919845000000"`) && !strings.Contains(page, `href="tel:+919845000000"`) {
		t.Errorf("call button missing: %s", page)
	}

	// The driver taps "In transit" on the update page.
	form := url.Values{"status": {"in_transit"}, "place": {"Vapi"}, "km": {"240"}}
	code, _ = call(t, "POST", f.public.URL+"/u/"+c.UpdateToken, "application/x-www-form-urlencoded", form.Encode())
	if code != http.StatusSeeOther {
		t.Fatalf("driver post: %d", code)
	}
	_, page = call(t, "GET", f.public.URL+"/t/"+c.PublicToken, "", "")
	if !strings.Contains(page, "In transit · Vapi") || !strings.Contains(page, "Expected Tue 8 Dec") {
		t.Errorf("tracking page not updated: %s", page)
	}

	// The update page refuses going backwards and says why.
	form = url.Values{"status": {"picked_up"}}
	code, page = call(t, "POST", f.public.URL+"/u/"+c.UpdateToken, "application/x-www-form-urlencoded", form.Encode())
	if code != 400 || !strings.Contains(page, "cannot go back") {
		t.Errorf("backward move: %d", code)
	}

	// The brand colour reaches the page.
	_, css := call(t, "GET", f.public.URL+"/brand.css", "", "")
	if !strings.Contains(css, "--tool:#b45309") {
		t.Errorf("brand css: %s", css)
	}

	// And the book was saved to disk, owner-only.
	info, err := os.Stat(f.dataFile)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("data file: %v %v", info, err)
	}
}

func TestPublicPortHasNoOfficeRoutes(t *testing.T) {
	f := newFixture(t)
	bookVia(t, f)
	for _, path := range []string{"/", "/index.html", "/api/state", "/api/consignments.csv", "/print?n=LR/2026-27/0001"} {
		if code, _ := call(t, "GET", f.public.URL+path, "", ""); code != 404 {
			t.Errorf("public %s: %d", path, code)
		}
	}
	if code, _ := call(t, "POST", f.public.URL+"/api/consignments", "application/json", booking); code != 404 && code != 405 {
		t.Errorf("public booking: %d", code)
	}
	if code, _ := call(t, "GET", f.public.URL+"/t/not-a-real-token-at-all", "", ""); code != 404 {
		t.Errorf("bad token: %d", code)
	}
	if code, _ := call(t, "GET", f.public.URL+"/assets/style.css", "", ""); code != 200 {
		t.Errorf("styles: %d", code)
	}
}

func TestOfficeWritesMustBeJSON(t *testing.T) {
	f := newFixture(t)
	code, _ := call(t, "POST", f.office.URL+"/api/consignments", "text/plain", booking)
	if code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain booking: %d", code)
	}
	code, _ = call(t, "POST", f.office.URL+"/api/consignments", "application/x-www-form-urlencoded", "origin=x")
	if code != http.StatusUnsupportedMediaType {
		t.Errorf("form booking: %d", code)
	}
	code, _ = call(t, "POST", f.office.URL+"/api/consignments", "application/json", `{"origin":"x","surprise":1}`)
	if code != 400 {
		t.Errorf("unknown field: %d", code)
	}
}

func TestRepliesAndCancelAndPrint(t *testing.T) {
	f := newFixture(t)
	c := bookVia(t, f).Consignment
	f.now = f.now.Add(6 * time.Hour)
	code, body := call(t, "POST", f.office.URL+"/api/replies", "application/json",
		`{"text":"08/12/26, 11:00 - Ravi: 1 picked Surat\n08/12/26, 12:00 - Ravi: 1 2 Vapi eta 10/12\nhello"}`)
	if code != 200 || strings.Count(body, `"applied"`) != 2 || strings.Count(body, `"skipped"`) != 1 {
		t.Fatalf("replies: %d %s", code, body)
	}
	_, body = call(t, "GET", f.office.URL+"/api/state", "", "")
	if !strings.Contains(body, `"date":"2026-12-10"`) {
		t.Errorf("state ETA: %s", body)
	}
	code, page := call(t, "GET", f.office.URL+"/print?n="+url.QueryEscape(c.Number), "", "")
	if code != 200 || !strings.Contains(page, "GJ05AB1234") || !strings.Contains(page, "Consignee") || !strings.Contains(page, "24ABCDE1234F1Z5") {
		t.Errorf("print: %d", code)
	}
	code, body = call(t, "POST", f.office.URL+"/api/cancel?n="+url.QueryEscape(c.Number), "application/json", `{"reason":"wrong party"}`)
	if code != 200 {
		t.Fatalf("cancel: %d %s", code, body)
	}
	_, page = call(t, "GET", f.office.URL+"/t/"+c.PublicToken, "", "")
	if !strings.Contains(page, "was cancelled") {
		t.Errorf("cancelled page: %s", page)
	}
	_, page = call(t, "GET", f.office.URL+"/u/"+c.UpdateToken, "", "")
	if !strings.Contains(page, "No more updates are needed") || strings.Contains(page, `name="status"`) {
		t.Errorf("driver page after cancel offers buttons")
	}

	// A reload from disk sees the same book.
	store, err := OpenStore(f.dataFile)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(b *track.Book) {
		if len(b.Consignments) != 1 || !b.Consignments[0].Cancelled || len(b.Consignments[0].Events) != 3 {
			t.Errorf("reloaded: %+v", b.Consignments)
		}
	})
}

func TestTelURL(t *testing.T) {
	if telURL("+91 98450-00000") != "tel:+919845000000" || telURL("javascript:1") != "" || telURL("12+34") != "" {
		t.Error("telURL")
	}
}
