package track

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestPublicViewLeaksNothingPrivate(t *testing.T) {
	b := New()
	now := at(2026, time.December, 1, 9, 0)
	in := sample()
	in.EWayBill, in.InvoiceRef, in.DriverPhone, in.DriverName = "331001234567", "INV-SECRET-9", "9000011111", "Ravi Driver"
	c, _, err := b.Book(in, now)
	if err != nil {
		t.Fatal(err)
	}
	c, _ = b.Apply(c.Number, Update{Status: PickedUp, Place: "Surat"}, now.Add(time.Hour))
	raw, _ := json.Marshal(Public(c, b.Settings, now.Add(2*time.Hour)))
	for _, secret := range []string{"98250", "9822012345", "24ABCDE1234F1Z5", "331001234567", "INV-SECRET-9", "9000011111", "Ravi", "Patil", "Kumar", c.UpdateToken, "GJ05"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("public view contains %q: %s", secret, raw)
		}
	}
	if !bytes.Contains(raw, []byte(`"Ramesh K. P."`)) {
		t.Errorf("consignee not masked as expected: %s", raw)
	}
}

func TestPublicViewStates(t *testing.T) {
	b := New()
	b.Settings.WhatsApp = "98450 00000"
	now := at(2026, time.December, 1, 9, 0)
	c := bookOne(t, b, now)

	v := Public(c, b.Settings, now)
	if v.Steps[0].State != "current" || v.Steps[1].State != "todo" || v.Headline != "Booked" {
		t.Errorf("booked: %+v", v)
	}
	if !strings.HasPrefix(v.WhatsAppURL, "https://wa.me/919845000000?text=") {
		t.Errorf("whatsapp: %s", v.WhatsAppURL)
	}

	c, _ = b.Apply(c.Number, Update{Status: InTransit, Place: "Vapi", ETA: "2026-12-03"}, now.Add(time.Hour))
	v = Public(c, b.Settings, now.Add(time.Hour))
	if v.Headline != "In transit · Vapi" || v.ETAText != "Expected Thu 3 Dec" || v.Steps[1].State != "done" || v.Steps[2].State != "current" {
		t.Errorf("transit: %+v", v)
	}
	if v.Events[0].Label != "In transit" || len(v.Events) != 2 {
		t.Errorf("timeline should be newest first: %+v", v.Events)
	}

	v = Public(c, b.Settings, at(2026, time.December, 5, 9, 0))
	if !strings.Contains(v.ETAText, "running late") {
		t.Errorf("overdue text: %s", v.ETAText)
	}

	c, _ = b.Apply(c.Number, Update{Status: Held, Note: "Ghat closed"}, now.Add(2*time.Hour))
	v = Public(c, b.Settings, now.Add(2*time.Hour))
	if v.Headline != "On hold: Ghat closed" || !v.Events[0].Alert || v.Steps[2].State != "current" {
		t.Errorf("held: %+v", v)
	}

	c, _ = b.Apply(c.Number, Update{Status: Delivered}, at(2026, time.December, 2, 16, 0))
	v = Public(c, b.Settings, at(2026, time.December, 9, 0, 0))
	if v.Headline != "Delivered on Wed 2 Dec" || v.ETAText != "" {
		t.Errorf("delivered: %+v", v)
	}
	for _, s := range v.Steps {
		if s.State != "done" {
			t.Errorf("step %s not done after delivery", s.Label)
		}
	}

	c2 := bookOne(t, b, now)
	c2, _ = b.Cancel(c2.Number, "Order withdrawn")
	v = Public(c2, b.Settings, now)
	if !v.Cancelled || len(v.Steps) != 0 || !strings.Contains(v.Headline, "cancelled") {
		t.Errorf("cancelled: %+v", v)
	}
}

func TestWhatsAppDigits(t *testing.T) {
	cases := []struct {
		in   string
		m    Market
		want string
	}{
		{"98450 12345", India, "919845012345"},
		{"098450 12345", India, "919845012345"},
		{"+91 98450-12345", India, "919845012345"},
		{"0917 123 4567", Philippines, "639171234567"},
		{"917 123 4567", Philippines, "639171234567"},
		{"+63 917 123 4567", Philippines, "639171234567"},
		{"12", India, ""},
		{"", India, ""},
	}
	for _, c := range cases {
		if got := WhatsAppDigits(c.in, c.m); got != c.want {
			t.Errorf("%q %s: %q, want %q", c.in, c.m, got, c.want)
		}
	}
	if u := WhatsAppURL("", India, "a b&c"); u != "https://wa.me/?text=a%20b%26c" {
		t.Errorf("url: %s", u)
	}
}

func TestMessages(t *testing.T) {
	b := New()
	b.Settings.PublicBase, b.Settings.BusinessName = "https://track.example.in", "Shivam Roadlines"
	c := bookOne(t, b, at(2026, time.December, 1, 9, 0))
	msg := CustomerMessage(b.Settings, c)
	if !strings.Contains(msg, "Hello Ramesh,") || !strings.Contains(msg, "https://track.example.in/t/"+c.PublicToken) || strings.Contains(msg, c.UpdateToken) {
		t.Errorf("customer: %s", msg)
	}
	msg = DriverMessage(b.Settings, c)
	if !strings.Contains(msg, "/u/"+c.UpdateToken) || !strings.Contains(msg, "1 picked up, 2 in transit") || !strings.Contains(msg, "Example: 1 2 Pune") {
		t.Errorf("driver: %s", msg)
	}
	// The example in the driver's message must itself parse.
	r, err := ParseReply("1 2 Pune", India, at(2026, time.December, 1, 9, 0))
	if err != nil || r.Status != InTransit {
		t.Errorf("example does not parse: %v", err)
	}
	if MaskName("  ") != "" || MaskName("Ana") != "Ana" || MaskName("maria dela cruz") != "maria D. C." {
		t.Error("MaskName")
	}
}

func TestCSVEscapesFormulas(t *testing.T) {
	b := New()
	in := sample()
	in.Goods = "=HYPERLINK(\"http://x\")"
	if _, _, err := b.Book(in, at(2026, time.December, 1, 9, 0)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := b.WriteCSV(&buf, at(2026, time.December, 1, 10, 0)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"'=HYPERLINK`) || strings.Count(buf.String(), "\n") != 2 {
		t.Errorf("csv: %s", buf.String())
	}
}
