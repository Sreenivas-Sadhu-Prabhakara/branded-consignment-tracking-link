package track

import (
	"strings"
	"testing"
	"time"
)

var ist = India.Zone()

func at(y int, mo time.Month, d, h, mi int) time.Time { return time.Date(y, mo, d, h, mi, 0, 0, ist) }

func sample() Consignment {
	return Consignment{
		Consignor:   Party{Name: "Shree Textiles", City: "Surat", Phone: "98250 12345", TaxID: "24ABCDE1234F1Z5"},
		Consignee:   Party{Name: "Ramesh Kumar Patil", City: "Pune", Phone: "9822012345"},
		Origin:      "Surat",
		Destination: "Pune",
		Vehicle:     "gj05 ab 1234",
		Goods:       "Cotton fabric rolls",
		Packages:    40,
		WeightKg:    1200,
		TaxPayer:    "Consignee",
		DistanceKm:  420,
	}
}

func bookOne(t *testing.T, b *Book, now time.Time) Consignment {
	t.Helper()
	c, _, err := b.Book(sample(), now)
	if err != nil {
		t.Fatalf("book: %v", err)
	}
	return c
}

func TestNumberingFollowsFinancialYear(t *testing.T) {
	b := New()
	c1 := bookOne(t, b, at(2027, time.March, 31, 23, 0))
	c2 := bookOne(t, b, at(2027, time.March, 31, 23, 30))
	c3 := bookOne(t, b, at(2027, time.April, 1, 0, 5))
	want := []string{"LR/2026-27/0001", "LR/2026-27/0002", "LR/2027-28/0001"}
	for i, c := range []Consignment{c1, c2, c3} {
		if c.Number != want[i] {
			t.Errorf("consignment %d numbered %s, want %s", i+1, c.Number, want[i])
		}
	}
	if c3.Serial != 1 || c3.Series != "2027-28" {
		t.Errorf("series/serial = %q/%d", c3.Series, c3.Serial)
	}
}

func TestFinancialYearUsesIndianClock(t *testing.T) {
	// 31 March 19:00 UTC is already 1 April 00:30 in India.
	utc := time.Date(2027, time.March, 31, 19, 0, 0, 0, time.UTC)
	if got := FinancialYear(utc, India); got != "2027-28" {
		t.Fatalf("got %s", got)
	}
}

func TestNumberingCalendarAndNone(t *testing.T) {
	b := New()
	b.Settings.Market, b.Settings.Series, b.Settings.Prefix = Philippines, SeriesCalendarYear, "DR"
	c := bookOne(t, b, time.Date(2026, time.December, 31, 23, 0, 0, 0, Philippines.Zone()))
	if c.Number != "DR/2026/0001" {
		t.Errorf("got %s", c.Number)
	}
	b.Settings.Series = SeriesNone
	c = bookOne(t, b, at(2027, time.January, 2, 10, 0))
	if c.Number != "DR/0001" {
		t.Errorf("got %s", c.Number)
	}
}

func TestManualNumberMustBeUnique(t *testing.T) {
	b := New()
	in := sample()
	in.Number = "A-1501"
	c, _, err := b.Book(in, at(2026, time.December, 1, 9, 0))
	if err != nil || c.Serial != 0 || c.Number != "A-1501" {
		t.Fatalf("manual book: %+v %v", c, err)
	}
	in.Number = "a-1501"
	if _, _, err := b.Book(in, at(2026, time.December, 1, 9, 5)); err == nil {
		t.Fatal("duplicate manual number accepted")
	}
	// The running series is untouched by a manual number.
	if c := bookOne(t, b, at(2026, time.December, 1, 9, 10)); c.Number != "LR/2026-27/0001" {
		t.Errorf("got %s", c.Number)
	}
}

func TestBookingValidation(t *testing.T) {
	now := at(2026, time.December, 1, 9, 0)
	cases := map[string]func(c *Consignment){
		"no consignor":       func(c *Consignment) { c.Consignor.Name = " " },
		"no consignee":       func(c *Consignment) { c.Consignee.Name = "" },
		"no origin":          func(c *Consignment) { c.Origin = "" },
		"no goods":           func(c *Consignment) { c.Goods = "" },
		"bad phone":          func(c *Consignment) { c.DriverPhone = "call me" },
		"negative packages":  func(c *Consignment) { c.Packages = -1 },
		"bad tax payer":      func(c *Consignment) { c.TaxPayer = "nobody" },
		"bad promised date":  func(c *Consignment) { c.PromisedBy = "12/12/2026" },
		"promised in past":   func(c *Consignment) { c.PromisedBy = "2026-11-30" },
		"booked in future":   func(c *Consignment) { c.BookedAt = now.Add(time.Hour) },
		"huge text":          func(c *Consignment) { c.Goods = strings.Repeat("x", 201) },
		"too long distances": func(c *Consignment) { c.DistanceKm = 20000 },
	}
	for name, mutate := range cases {
		b := New()
		in := sample()
		mutate(&in)
		if _, _, err := b.Book(in, now); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if len(b.Consignments) != 0 {
			t.Errorf("%s: rejected booking still added", name)
		}
	}
}

func TestBookingCleansAndWarns(t *testing.T) {
	b := New()
	in := sample()
	in.Vehicle, in.TaxPayer, in.EWayBill = "", "", "1234"
	c, warnings, err := b.Book(in, at(2026, time.December, 1, 9, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 3 {
		t.Errorf("want 3 warnings (vehicle, tax payer, e-way bill), got %q", warnings)
	}
	if len(c.Events) != 1 || c.Events[0].Status != Booked {
		t.Errorf("booking should start the timeline: %+v", c.Events)
	}
	if c.PublicToken == c.UpdateToken || len(c.PublicToken) != 24 {
		t.Errorf("tokens: %q %q", c.PublicToken, c.UpdateToken)
	}
	in = sample()
	c, warnings, _ = b.Book(in, at(2026, time.December, 1, 9, 0))
	if len(warnings) != 0 || c.Vehicle != "GJ05 AB 1234" || c.TaxPayer != "consignee" {
		t.Errorf("clean booking: %q %q %q", warnings, c.Vehicle, c.TaxPayer)
	}
	b.Settings.Market = Philippines
	in.Vehicle, in.TaxPayer = "", ""
	if _, warnings, _ = b.Book(in, at(2026, time.December, 1, 9, 0)); len(warnings) != 0 {
		t.Errorf("GST warnings shown for a Philippine booking: %q", warnings)
	}
}

func TestJourneyOnlyGoesForward(t *testing.T) {
	b := New()
	now := at(2026, time.December, 1, 9, 0)
	c := bookOne(t, b, now)
	step := func(s Status, place, note string, mins int) error {
		_, err := b.Apply(c.Number, Update{Status: s, Place: place, Note: note, At: now.Add(time.Duration(mins) * time.Minute)}, now.Add(48*time.Hour))
		return err
	}
	if err := step(Booked, "", "", 1); err == nil {
		t.Error("booked accepted as an update")
	}
	for i, s := range []Status{PickedUp, InTransit, AtHub, InTransit} {
		if err := step(s, "somewhere", "", 10*(i+1)); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := step(PickedUp, "", "", 60); err == nil {
		t.Error("went back to picked up")
	}
	if err := step(Held, "Kasara", "", 70); err == nil {
		t.Error("hold accepted without a reason")
	}
	if err := step(Held, "Kasara", "Ghat closed", 80); err != nil {
		t.Fatal(err)
	}
	// After a hold the truck carries on from where it had got to, not from zero.
	if err := step(PickedUp, "", "", 90); err == nil {
		t.Error("hold reset the journey")
	}
	if err := step(OutForDelivery, "Pune", "", 100); err != nil {
		t.Fatal(err)
	}
	if err := step(Delivered, "", "Received by Ramesh", 110); err != nil {
		t.Fatal(err)
	}
	if err := step(Held, "", "late note", 120); err == nil {
		t.Error("update accepted after delivery")
	}
	if _, err := b.Cancel(c.Number, "typo"); err == nil {
		t.Error("cancelled a delivered consignment")
	}
}

func TestUpdateTimeRules(t *testing.T) {
	b := New()
	now := at(2026, time.December, 1, 9, 0)
	c := bookOne(t, b, now)
	if _, err := b.Apply(c.Number, Update{Status: PickedUp, At: now.Add(-time.Hour)}, now); err == nil {
		t.Error("update before booking accepted")
	}
	if _, err := b.Apply(c.Number, Update{Status: PickedUp, At: now.Add(time.Hour)}, now); err == nil {
		t.Error("update in the future accepted")
	}
	if _, err := b.Apply(c.Number, Update{Status: PickedUp, ETA: "2026-11-30"}, now); err == nil {
		t.Error("ETA in the past accepted")
	}
	if _, err := b.Apply(c.Number, Update{Status: PickedUp, Source: "carrier-pigeon"}, now); err == nil {
		t.Error("unknown source accepted")
	}
	got, err := b.Apply(c.Number, Update{Status: PickedUp, Place: "  Surat   godown "}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	last := got.Last()
	if last.Place != "Surat godown" || last.Source != "office" || !last.At.Equal(now.Add(time.Minute)) {
		t.Errorf("last event %+v", last)
	}
}

func TestCancelAndRotate(t *testing.T) {
	b := New()
	now := at(2026, time.December, 1, 9, 0)
	c := bookOne(t, b, now)
	if _, err := b.Cancel(c.Number, " "); err == nil {
		t.Error("cancel without reason")
	}
	old := c.PublicToken
	r, err := b.Rotate(c.Number, "public")
	if err != nil || r.PublicToken == old || r.UpdateToken != c.UpdateToken {
		t.Fatalf("rotate: %v", err)
	}
	if _, ok := b.ByPublicToken(old); ok {
		t.Error("old link still works")
	}
	if got, ok := b.ByPublicToken(r.PublicToken); !ok || got.Number != c.Number {
		t.Error("new link does not work")
	}
	if _, ok := b.ByPublicToken(""); ok {
		t.Error("empty token matched")
	}
	if _, err := b.Cancel(c.Number, "Customer called off the order"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Apply(c.Number, Update{Status: PickedUp}, now); err == nil {
		t.Error("update accepted on a cancelled consignment")
	}
	if _, _, err := b.Edit(c.Number, sample()); err == nil {
		t.Error("edited a cancelled consignment")
	}
}

func TestEditKeepsIdentity(t *testing.T) {
	b := New()
	now := at(2026, time.December, 1, 9, 0)
	c := bookOne(t, b, now)
	in := sample()
	in.Number, in.PublicToken, in.Vehicle = "HACK", "x", "MH12 XY 9999"
	got, _, err := b.Edit(c.Number, in)
	if err != nil {
		t.Fatal(err)
	}
	if got.Number != c.Number || got.PublicToken != c.PublicToken || got.Vehicle != "MH12 XY 9999" || len(got.Events) != 1 {
		t.Errorf("edit changed identity: %+v", got)
	}
}

func TestResolve(t *testing.T) {
	b := New()
	c1 := bookOne(t, b, at(2027, time.March, 30, 9, 0)) // LR/2026-27/0001
	c2 := bookOne(t, b, at(2027, time.April, 2, 9, 0))  // LR/2027-28/0001
	c3 := bookOne(t, b, at(2027, time.April, 2, 10, 0)) // LR/2027-28/0002
	if got, err := b.Resolve("lr/2027-28/0002"); err != nil || got.Number != c3.Number {
		t.Errorf("full number: %v %v", got.Number, err)
	}
	if got, err := b.Resolve("#2"); err != nil || got.Number != c3.Number {
		t.Errorf("running number: %v %v", got.Number, err)
	}
	if _, err := b.Resolve("1"); err == nil || !strings.Contains(err.Error(), "full LR number") {
		t.Errorf("ambiguous 1 resolved: %v", err)
	}
	// Once last year's 0001 is delivered, "1" can only mean this year's.
	if _, err := b.Apply(c1.Number, Update{Status: Delivered}, at(2027, time.April, 3, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Resolve("LR-1"); err != nil || got.Number != c2.Number {
		t.Errorf("after delivery: %v %v", got.Number, err)
	}
	if _, err := b.Resolve("99"); err == nil {
		t.Error("unknown number resolved")
	}
}

func TestSettingsValidate(t *testing.T) {
	good := DefaultSettings()
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := []func(s *Settings){
		func(s *Settings) { s.BusinessName = "" },
		func(s *Settings) { s.Accent = "red" },
		func(s *Settings) { s.Prefix = "LR/" },
		func(s *Settings) { s.Series = "monthly" },
		func(s *Settings) { s.KmPerDay = 0 },
		func(s *Settings) { s.StaleHours = 1000 },
		func(s *Settings) { s.PublicBase = "track.example.in" },
		func(s *Settings) { s.PublicBase = "javascript:alert(1)" },
		func(s *Settings) { s.Market = "US" },
	}
	for i, mutate := range bad {
		s := DefaultSettings()
		mutate(&s)
		if err := s.Validate(); err == nil {
			t.Errorf("case %d accepted: %+v", i, s)
		}
	}
	s := Settings{Market: Philippines, PublicBase: "https://track.example.ph/ "}
	s.Normalise()
	if s.Series != SeriesCalendarYear || s.PublicBase != "https://track.example.ph" || s.KmPerDay != DefaultKmPerDay {
		t.Errorf("normalise: %+v", s)
	}
}

func TestSeriesSummary(t *testing.T) {
	b := New()
	for d := 1; d <= 3; d++ {
		bookOne(t, b, at(2026, time.December, d, 9, 0))
	}
	in := sample()
	in.Number = "OLD-77"
	if _, _, err := b.Book(in, at(2026, time.December, 4, 9, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Cancel("LR/2026-27/0002", "duplicate booking"); err != nil {
		t.Fatal(err)
	}
	// A hand-edited file that lost number 3's predecessor shows as a hole.
	b.Consignments[0].Serial = 0
	b.Consignments[0].Number = "LOST"
	got := b.Series()
	if len(got) != 2 {
		t.Fatalf("series: %+v", got)
	}
	fy := got[1]
	if got[0].Series != "manual" || got[0].Count != 2 {
		t.Errorf("manual: %+v", got[0])
	}
	if fy.Series != "2026-27" || fy.First != 2 || fy.Last != 3 || len(fy.Missing) != 1 || fy.Missing[0] != 1 {
		t.Errorf("fy: %+v", fy)
	}
	if len(fy.Cancelled) != 1 || fy.Cancelled[0] != "LR/2026-27/0002" {
		t.Errorf("cancelled: %+v", fy.Cancelled)
	}
}

func TestNormaliseSortsTimeline(t *testing.T) {
	b := &Book{Consignments: []Consignment{{Number: "X", Events: []Event{
		{At: at(2026, time.December, 2, 9, 0), Status: InTransit},
		{At: at(2026, time.December, 1, 9, 0), Status: Booked},
	}}}}
	b.Normalise()
	if b.Consignments[0].Events[0].Status != Booked || b.Settings.Prefix != DefaultPrefix {
		t.Errorf("normalise: %+v", b)
	}
}

func TestInkOn(t *testing.T) {
	for hex, want := range map[string]string{"#0e7490": "#ffffff", "#facc15": "#111111", "#000000": "#ffffff", "#ffffff": "#111111", "bad": "#ffffff"} {
		if got := InkOn(hex); got != want {
			t.Errorf("%s: %s, want %s", hex, got, want)
		}
	}
}

func TestEWayBillNumberLengths(t *testing.T) {
	// Either side of the proposed change on 1 January 2027, 12 and 14 digits
	// pass; another shape warns but the booking still goes through.
	for _, now := range []time.Time{at(2026, time.December, 31, 23, 0), at(2027, time.January, 1, 9, 0)} {
		for no, wantWarning := range map[string]bool{
			"": false, "331001234567": false, "33100123456789": false, "3310 0123 4567 89": false,
			"33100123456": true, "3310012345678": true, "331001234567890": true, "33100123456A": true,
		} {
			in := sample()
			in.EWayBill = no
			c, warnings, err := New().Book(in, now)
			if err != nil || c.EWayBill != no {
				t.Errorf("%q on %s: saved %q, %v", no, now, c.EWayBill, err)
			}
			if got := strings.Contains(strings.Join(warnings, " "), "e-way bill"); got != wantWarning {
				t.Errorf("%q on %s: warnings %q", no, now, warnings)
			}
		}
	}
}
