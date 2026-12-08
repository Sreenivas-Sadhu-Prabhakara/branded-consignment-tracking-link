package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/branded-consignment-tracking-link/internal/track"
)

// maxBodyBytes caps every request body. A pasted WhatsApp export of a busy
// week is a few hundred kilobytes; nothing else the office sends is large.
const maxBodyBytes = 2 << 20

const pageCSP = "default-src 'self'; base-uri 'none'; img-src 'self' data:; style-src 'self'; script-src 'self'; " +
	"font-src 'self'; form-action 'self'; frame-ancestors 'none'"

// App serves the office interface and the public pages over one Store.
type App struct {
	store *Store
	ui    fs.FS
	tpl   *template.Template
	now   func() time.Time
}

// NewApp parses the page templates once at startup.
func NewApp(store *Store, ui fs.FS, templates fs.FS, now func() time.Time) (*App, error) {
	tpl, err := template.ParseFS(templates, "tpl/*.html")
	if err != nil {
		return nil, fmt.Errorf("could not parse the page templates: %w", err)
	}
	return &App{store: store, ui: ui, tpl: tpl, now: now}, nil
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", pageCSP)
		next.ServeHTTP(w, r)
	})
}

// PublicHandler serves only what a customer or a driver may reach: a
// tracking page, an update page, the brand colour and the shared styles.
// Everything else is a 404, so the office API is never on the public port.
func (a *App) PublicHandler() http.Handler {
	mux := http.NewServeMux()
	a.publicRoutes(mux)
	mux.Handle("GET /assets/", http.FileServerFS(a.ui))
	return headers(mux)
}

// OfficeHandler is everything: the office interface and API, and the public
// pages too so the owner can preview a link before sending it.
func (a *App) OfficeHandler() http.Handler {
	mux := http.NewServeMux()
	a.publicRoutes(mux)
	mux.Handle("GET /", http.FileServerFS(a.ui))
	mux.HandleFunc("GET /print", a.handlePrint)

	mux.HandleFunc("GET /api/state", a.handleState)
	mux.HandleFunc("GET /api/consignment", a.handleDetail)
	mux.HandleFunc("GET /api/consignments.csv", a.handleCSV)
	mux.HandleFunc("POST /api/consignments", a.handleBook)
	mux.HandleFunc("PUT /api/consignment", a.handleEdit)
	mux.HandleFunc("POST /api/update", a.handleUpdate)
	mux.HandleFunc("POST /api/cancel", a.handleCancel)
	mux.HandleFunc("POST /api/rotate", a.handleRotate)
	mux.HandleFunc("POST /api/replies", a.handleReplies)
	mux.HandleFunc("PUT /api/settings", a.handleSettings)
	return headers(jsonOnly(mux))
}

// jsonOnly refuses a write to the office API that is not JSON. A page on
// another site can make a browser send a plain form to 127.0.0.1, but it
// cannot send application/json without a CORS preflight this server never
// approves — so this one check closes the cross-site door.
func jsonOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet {
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, fmt.Errorf("send JSON"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) publicRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /t/{token}", a.handleTrack)
	mux.HandleFunc("GET /u/{token}", a.handleDriverPage)
	mux.HandleFunc("POST /u/{token}", a.handleDriverPost)
	mux.HandleFunc("GET /brand.css", a.handleBrandCSS)
}

// ---------- public pages ----------

func (a *App) handleBrandCSS(w http.ResponseWriter, r *http.Request) {
	var accent string
	a.store.Read(func(b *track.Book) { accent = b.Settings.Accent })
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	// The accent was checked to be #rrggbb when it was saved.
	fmt.Fprintf(w, ":root{--tool:%s;--tool-ink:%s}\n", accent, track.InkOn(accent))
}

type trackPage struct {
	track.PublicView
	TelURL template.URL
}

// telURL builds a tel: link from the digits of a phone number. html/template
// refuses tel: links it did not build itself, and building it from digits
// alone means nothing else from the settings can ride along in it.
func telURL(phone string) template.URL {
	var b strings.Builder
	for i, r := range strings.TrimSpace(phone) {
		if (r >= '0' && r <= '9') || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() < 5 {
		return ""
	}
	return template.URL("tel:" + b.String())
}

func (a *App) handleTrack(w http.ResponseWriter, r *http.Request) {
	var view track.PublicView
	var found bool
	a.store.Read(func(b *track.Book) {
		c, ok := b.ByPublicToken(r.PathValue("token"))
		if ok {
			view, found = track.Public(c, b.Settings, a.now()), true
		}
	})
	if !found {
		a.render(w, http.StatusNotFound, "missing.html", nil)
		return
	}
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	a.render(w, http.StatusOK, "track.html", trackPage{PublicView: view, TelURL: telURL(view.Phone)})
}

type driverPage struct {
	Token    string
	Business string
	Number   string
	Route    string
	Vehicle  string
	Current  string
	LastAt   string
	Options  []statusOption
	Closed   string
	Done     string
	Error    string
	Form     driverForm
	Today    string
}

type statusOption struct {
	Code  track.Status
	Label string
	Alert bool
}

type driverForm struct {
	Place, Note, ETA, Km string
}

func (a *App) driverView(token string) (driverPage, bool) {
	var p driverPage
	var found bool
	a.store.Read(func(b *track.Book) {
		c, ok := b.ByUpdateToken(token)
		if !ok {
			return
		}
		found = true
		m := b.Settings.Market
		p = driverPage{
			Token: token, Business: b.Settings.BusinessName, Number: c.Number,
			Route: c.Origin + " → " + c.Destination, Vehicle: c.Vehicle,
			Current: c.Current().Label(),
			LastAt:  c.Last().At.In(m.Zone()).Format("2 Jan 15:04"),
			Today:   track.DateOf(a.now(), m),
		}
		switch {
		case c.Cancelled:
			p.Closed = "This booking was cancelled. No more updates are needed."
		case c.Current().Terminal():
			p.Closed = "This consignment is " + strings.ToLower(c.Current().Label()) + ". No more updates are needed."
		}
		for _, s := range track.Codes {
			if track.CheckMove(c, s) == nil {
				p.Options = append(p.Options, statusOption{Code: s, Label: s.Label(), Alert: s == track.Held || s == track.Returned})
			}
		}
	})
	return p, found
}

func (a *App) handleDriverPage(w http.ResponseWriter, r *http.Request) {
	p, ok := a.driverView(r.PathValue("token"))
	if !ok {
		a.render(w, http.StatusNotFound, "missing.html", nil)
		return
	}
	if s, err := track.ParseStatus(r.URL.Query().Get("ok")); err == nil {
		p.Done = "Saved: " + s.Label() + ". The customer's page shows it now."
	}
	a.render(w, http.StatusOK, "update.html", p)
}

func (a *App) handleDriverPost(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "could not read the form", http.StatusBadRequest)
		return
	}
	form := driverForm{
		Place: r.PostForm.Get("place"), Note: r.PostForm.Get("note"),
		ETA: r.PostForm.Get("eta"), Km: strings.TrimSpace(r.PostForm.Get("km")),
	}
	fail := func(err error) {
		p, ok := a.driverView(token)
		if !ok {
			a.render(w, http.StatusNotFound, "missing.html", nil)
			return
		}
		p.Error, p.Form = err.Error(), form
		a.render(w, http.StatusBadRequest, "update.html", p)
	}
	status, err := track.ParseStatus(r.PostForm.Get("status"))
	if err != nil {
		fail(err)
		return
	}
	km := 0
	if form.Km != "" {
		if km, err = strconv.Atoi(form.Km); err != nil {
			fail(fmt.Errorf("kilometres left must be a whole number"))
			return
		}
	}
	found := false
	err = a.store.Write(func(b *track.Book) error {
		c, ok := b.ByUpdateToken(token)
		if !ok {
			return nil
		}
		found = true
		_, err := b.Apply(c.Number, track.Update{
			Status: status, Place: form.Place, Note: form.Note, ETA: form.ETA, RemainingKm: km, Source: "form",
		}, a.now())
		return err
	})
	if !found {
		a.render(w, http.StatusNotFound, "missing.html", nil)
		return
	}
	if err != nil {
		fail(err)
		return
	}
	http.Redirect(w, r, "/u/"+token+"?ok="+string(status), http.StatusSeeOther)
}

func (a *App) render(w http.ResponseWriter, status int, name string, data any) {
	var buf strings.Builder
	if err := a.tpl.ExecuteTemplate(&buf, name, data); err != nil {
		http.Error(w, "could not draw the page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, buf.String())
}

// ---------- office reads ----------

type statusInfo struct {
	Code  track.Status `json:"code"`
	Label string       `json:"label"`
}

type stateResponse struct {
	Now      string                `json:"now"`
	Today    string                `json:"today"`
	DataFile string                `json:"dataFile"`
	Settings track.Settings        `json:"settings"`
	Rows     []track.Row           `json:"rows"`
	Counts   track.Counts          `json:"counts"`
	Series   []track.SeriesSummary `json:"series"`
	Statuses []statusInfo          `json:"statuses"`
}

func (a *App) handleState(w http.ResponseWriter, r *http.Request) {
	now := a.now()
	out := stateResponse{DataFile: a.store.Path()}
	for _, s := range track.AllStatuses() {
		out.Statuses = append(out.Statuses, statusInfo{s, s.Label()})
	}
	a.store.Read(func(b *track.Book) {
		out.Settings = b.Settings
		out.Now = now.In(b.Settings.Market.Zone()).Format(time.RFC3339)
		out.Today = track.DateOf(now, b.Settings.Market)
		out.Rows, out.Counts = b.Board(now)
		out.Series = b.Series()
	})
	writeJSON(w, http.StatusOK, out)
}

type detailResponse struct {
	Consignment     track.Consignment `json:"consignment"`
	StatusLabel     string            `json:"statusLabel"`
	ETA             track.Estimate    `json:"eta"`
	TrackingURL     string            `json:"trackingUrl"`
	UpdateURL       string            `json:"updateUrl"`
	CustomerMessage string            `json:"customerMessage"`
	DriverMessage   string            `json:"driverMessage"`
	CustomerWA      string            `json:"customerWa"`
	DriverWA        string            `json:"driverWa"`
	LinksArePublic  bool              `json:"linksArePublic"`
	Next            []statusInfo      `json:"next"`
	Warnings        []string          `json:"warnings"`
}

func detail(b *track.Book, c track.Consignment, now time.Time, warnings []string) detailResponse {
	s := b.Settings
	d := detailResponse{
		Consignment: c, StatusLabel: c.Current().Label(),
		ETA:         track.EstimateDelivery(c, s.Market, now, s.KmPerDay),
		TrackingURL: track.TrackingURL(s, c), UpdateURL: track.UpdateURL(s, c),
		CustomerMessage: track.CustomerMessage(s, c), DriverMessage: track.DriverMessage(s, c),
		LinksArePublic: s.PublicBase != "",
		Next:           []statusInfo{}, Warnings: warnings,
	}
	if c.Cancelled {
		d.StatusLabel = "Cancelled"
	}
	d.CustomerWA = track.WhatsAppURL(c.Consignee.Phone, s.Market, d.CustomerMessage)
	d.DriverWA = track.WhatsAppURL(c.DriverPhone, s.Market, d.DriverMessage)
	for _, st := range track.Codes {
		if track.CheckMove(c, st) == nil {
			d.Next = append(d.Next, statusInfo{st, st.Label()})
		}
	}
	if d.Warnings == nil {
		d.Warnings = []string{}
	}
	return d
}

func (a *App) handleDetail(w http.ResponseWriter, r *http.Request) {
	number := r.URL.Query().Get("n")
	var out detailResponse
	var found bool
	a.store.Read(func(b *track.Book) {
		if c, ok := b.Find(number); ok {
			out, found = detail(b, c, a.now(), nil), true
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no consignment %s in the book", number))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="consignments.csv"`)
	a.store.Read(func(b *track.Book) { _ = b.WriteCSV(w, a.now()) })
}

type printPage struct {
	Settings    track.Settings
	C           track.Consignment
	BookedOn    string
	TaxPayer    string
	India       bool
	TrackingURL string
}

func (a *App) handlePrint(w http.ResponseWriter, r *http.Request) {
	var p printPage
	var found bool
	a.store.Read(func(b *track.Book) {
		c, ok := b.Find(r.URL.Query().Get("n"))
		if !ok {
			return
		}
		found = true
		p = printPage{
			Settings: b.Settings, C: c, India: b.Settings.Market == track.India,
			BookedOn:    c.BookedAt.In(b.Settings.Market.Zone()).Format("02 Jan 2006 15:04"),
			TrackingURL: track.TrackingURL(b.Settings, c),
		}
		switch c.TaxPayer {
		case "consignor":
			p.TaxPayer = "Consignor"
		case "consignee":
			p.TaxPayer = "Consignee"
		case "gta":
			p.TaxPayer = "Goods transport agency"
		}
	})
	if !found {
		a.render(w, http.StatusNotFound, "missing.html", nil)
		return
	}
	a.render(w, http.StatusOK, "print.html", p)
}

// ---------- office writes ----------

func (a *App) handleBook(w http.ResponseWriter, r *http.Request) {
	var in track.Consignment
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out detailResponse
	err := a.store.Write(func(b *track.Book) error {
		in.BookedAt = time.Time{}
		c, warnings, err := b.Book(in, a.now())
		if err == nil {
			out = detail(b, c, a.now(), warnings)
		}
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleEdit(w http.ResponseWriter, r *http.Request) {
	var in track.Consignment
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	a.write(w, func(b *track.Book) (track.Consignment, []string, error) {
		return b.Edit(r.URL.Query().Get("n"), in)
	})
}

func (a *App) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var in track.Update
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Source = "office"
	a.write(w, func(b *track.Book) (track.Consignment, []string, error) {
		c, err := b.Apply(r.URL.Query().Get("n"), in, a.now())
		return c, nil, err
	})
}

func (a *App) handleCancel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	a.write(w, func(b *track.Book) (track.Consignment, []string, error) {
		c, err := b.Cancel(r.URL.Query().Get("n"), in.Reason)
		return c, nil, err
	})
}

func (a *App) handleRotate(w http.ResponseWriter, r *http.Request) {
	a.write(w, func(b *track.Book) (track.Consignment, []string, error) {
		c, err := b.Rotate(r.URL.Query().Get("n"), r.URL.Query().Get("which"))
		return c, nil, err
	})
}

// write runs one consignment change and answers with its fresh detail.
func (a *App) write(w http.ResponseWriter, fn func(b *track.Book) (track.Consignment, []string, error)) {
	var out detailResponse
	err := a.store.Write(func(b *track.Book) error {
		c, warnings, err := fn(b)
		if err == nil {
			out = detail(b, c, a.now(), warnings)
		}
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *App) handleReplies(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var results []track.ReplyResult
	// Each line is validated on its own; the ones that apply are saved even
	// if others in the paste fail.
	if err := a.store.Write(func(b *track.Book) error {
		results = b.ApplyReplies(in.Text, a.now())
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in track.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.Normalise()
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := a.store.Write(func(b *track.Book) error { b.Settings = in; return nil }); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	a.handleState(w, r)
}

// ---------- plumbing ----------

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
