package track

import (
	"errors"
	"testing"
	"time"
)

func TestParseReplyForms(t *testing.T) {
	now := at(2026, time.December, 10, 9, 0)
	cases := []struct {
		line string
		want Reply
	}{
		{"42 2 Nashik", Reply{Ref: "42", Status: InTransit, Place: "Nashik"}},
		{"LR/2026-27/0042 transit Nashik 240km", Reply{Ref: "LR/2026-27/0042", Status: InTransit, Place: "Nashik", RemainingKm: 240}},
		{"#42 in transit Igatpuri km 180", Reply{Ref: "42", Status: InTransit, Place: "Igatpuri", RemainingKm: 180}},
		{"42 hub Bhiwandi eta 12/12", Reply{Ref: "42", Status: AtHub, Place: "Bhiwandi", ETA: "2026-12-12"}},
		{"42 out for delivery Hadapsar", Reply{Ref: "42", Status: OutForDelivery, Place: "Hadapsar"}},
		{"42 held Kasara ghat - landslide, road shut", Reply{Ref: "42", Status: Held, Place: "Kasara ghat", Note: "landslide, road shut"}},
		{"42 6 tyre burst", Reply{Ref: "42", Status: Held, Note: "tyre burst"}},
		{"42 delivered Ramesh", Reply{Ref: "42", Status: Delivered, Note: "Received by Ramesh"}},
		{"42 DEL", Reply{Ref: "42", Status: Delivered}},
		{"LR 42 picked eta tomorrow", Reply{Ref: "42", Status: PickedUp, ETA: "2026-12-11"}},
		{"42 transit 300 km eta +2", Reply{Ref: "42", Status: InTransit, RemainingKm: 300, ETA: "2026-12-12"}},
		{"42 transit eta 3/1", Reply{Ref: "42", Status: InTransit, ETA: "2027-01-03"}},
	}
	for _, c := range cases {
		got, err := ParseReply(c.line, India, now)
		if err != nil {
			t.Errorf("%q: %v", c.line, err)
			continue
		}
		if got != c.want {
			t.Errorf("%q:\n got %+v\nwant %+v", c.line, got, c.want)
		}
	}
}

func TestParseReplyWhatsAppPrefixes(t *testing.T) {
	now := at(2026, time.December, 10, 9, 0)
	got, err := ParseReply("[2:32 pm, 08/12/2026] Ravi Driver: 42 2 Nashik", India, now)
	if err != nil {
		t.Fatal(err)
	}
	if got.From != "Ravi Driver" || !got.At.Equal(at(2026, time.December, 8, 14, 32)) || got.Place != "Nashik" {
		t.Errorf("copied: %+v", got)
	}
	got, err = ParseReply("08/12/26, 14:32 - Ravi: 42 hub Bhiwandi", India, now)
	if err != nil || got.From != "Ravi" || !got.At.Equal(at(2026, time.December, 8, 14, 32)) {
		t.Errorf("export: %+v %v", got, err)
	}
	// Narrow no-break space before "pm", as newer phones export it.
	got, err = ParseReply("12/8/26, 2:32\u202fpm - Jun: 42 transit Tarlac", Philippines, now)
	ph := time.Date(2026, time.December, 8, 14, 32, 0, 0, Philippines.Zone())
	if err != nil || !got.At.Equal(ph) {
		t.Errorf("PH month-first: %+v %v", got, err)
	}
	got, err = ParseReply("[12:05 am, 08/12/2026] Ravi: 42 2", India, now)
	if err != nil || got.At.Hour() != 0 {
		t.Errorf("12 am: %+v %v", got, err)
	}
	if _, err := ParseReply("31/02/26, 10:00 - Ravi: 42 2", India, now); err == nil {
		t.Error("impossible chat date accepted")
	}
}

func TestParseReplyRejects(t *testing.T) {
	now := at(2026, time.December, 10, 9, 0)
	notUpdates := []string{
		"Good morning sir",
		"08/12/26, 14:30 - Messages and calls are end-to-end encrypted.",
		"08/12/26, 14:31 - Ravi: ok",
		"",
		"Reached",
	}
	for _, line := range notUpdates {
		if _, err := ParseReply(line, India, now); !errors.Is(err, ErrNotAnUpdate) {
			t.Errorf("%q: want not-an-update, got %v", line, err)
		}
	}
	errorsWanted := []string{
		"42 flying Nashik",
		"42 9",
		"42 transit eta 31/02",
		"42 transit eta someday",
		"42 transit eta +99",
	}
	for _, line := range errorsWanted {
		if _, err := ParseReply(line, India, now); err == nil || errors.Is(err, ErrNotAnUpdate) {
			t.Errorf("%q: want a parse error, got %v", line, err)
		}
	}
}

func TestLooseDateMarketOrder(t *testing.T) {
	now := at(2026, time.December, 10, 9, 0)
	in, _ := parseLooseDate("12/1", India, now)
	ph, _ := parseLooseDate("12/1", Philippines, now)
	if in != "2027-01-12" || ph != "2026-12-01" && ph != "2027-12-01" {
		t.Errorf("IN %s PH %s", in, ph)
	}
	if ph != "2027-12-01" {
		// 1 December has passed by 10 December, so it means next year.
		t.Errorf("PH past date should roll to next year: %s", ph)
	}
	if d, _ := parseLooseDate("2026-12-25", India, now); d != "2026-12-25" {
		t.Errorf("iso: %s", d)
	}
	if d, _ := parseLooseDate("25-12-26", India, now); d != "2026-12-25" {
		t.Errorf("dd-mm-yy: %s", d)
	}
}

func TestApplyReplies(t *testing.T) {
	b := New()
	now := at(2026, time.December, 8, 9, 0)
	c := bookOne(t, b, now)
	text := "08/12/26, 09:30 - Messages and calls are end-to-end encrypted.\n" +
		"08/12/26, 10:00 - Ravi: 1 picked Surat\n" +
		"08/12/26, 14:32 - Ravi: 1 2 Vapi 300km\n" +
		"08/12/26, 14:32 - Ravi: 1 2 Vapi 300km\n" +
		"08/12/26, 15:00 - Ravi: 1 picked again\n" +
		"08/12/26, 15:05 - Ravi: 77 2 nowhere\n" +
		"\n" +
		"08/12/26, 16:00 - Ravi: 1 flying\n"
	results := b.ApplyReplies(text, at(2026, time.December, 8, 17, 0))
	want := []string{"skipped", "applied", "applied", "skipped", "error", "error", "error"}
	if len(results) != len(want) {
		t.Fatalf("results: %+v", results)
	}
	for i, r := range results {
		if r.Outcome != want[i] {
			t.Errorf("line %d %q: %s (%s), want %s", r.Line, r.Text, r.Outcome, r.Message, want[i])
		}
	}
	got, _ := b.Find(c.Number)
	if len(got.Events) != 3 || got.Last().Source != "whatsapp" || got.Last().By != "Ravi" || got.Last().RemainingKm != 300 {
		t.Errorf("timeline: %+v", got.Events)
	}
}

// The worked example on the explainer page, run for real.
func TestWorkedExample(t *testing.T) {
	b := New()
	c := bookOne(t, b, at(2026, time.December, 8, 9, 0))
	paste := "08/12/26, 11:00 - Ravi: 1 1 Surat godown\n" +
		"08/12/26, 15:40 - Ravi: 1 2 Vapi 240km\n"
	for _, r := range b.ApplyReplies(paste, at(2026, time.December, 8, 16, 0)) {
		if r.Outcome != "applied" {
			t.Fatalf("%+v", r)
		}
	}
	c, _ = b.Find(c.Number)
	v := Public(c, b.Settings, at(2026, time.December, 8, 16, 0))
	if v.Headline != "In transit · Vapi" || v.ETAText != "Expected Tue 8 Dec" || v.ETA.Basis != "Worked out from 240 km left on 8 Dec at about 300 km a day" {
		t.Errorf("after Vapi: %q %q %q", v.Headline, v.ETAText, v.ETA.Basis)
	}
	paste = "08/12/26, 21:10 - Ravi: 1 6 Kasara ghat - landslide\n" +
		"09/12/26, 06:30 - Ravi: 1 2 Igatpuri eta 9/12\n"
	results := b.ApplyReplies(paste, at(2026, time.December, 9, 7, 0))
	for _, r := range results {
		if r.Outcome != "applied" {
			t.Fatalf("%+v", r)
		}
	}
	c, _ = b.Find(c.Number)
	if e := c.Events[3]; e.Status != Held || e.Place != "Kasara ghat" || e.Note != "landslide" {
		t.Errorf("hold: %+v", e)
	}
	v = Public(c, b.Settings, at(2026, time.December, 9, 7, 0))
	if v.ETA.Date != "2026-12-09" || v.Headline != "In transit · Igatpuri" {
		t.Errorf("after Igatpuri: %+v", v)
	}
}
