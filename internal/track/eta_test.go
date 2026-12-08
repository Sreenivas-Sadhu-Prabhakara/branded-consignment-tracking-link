package track

import (
	"strings"
	"testing"
	"time"
)

func journey(events ...Event) Consignment {
	c := Consignment{Number: "LR/1", BookedAt: at(2026, time.December, 1, 9, 0)}
	c.Events = append([]Event{{At: c.BookedAt, Status: Booked}}, events...)
	return c
}

func TestEstimatePrecedence(t *testing.T) {
	now := at(2026, time.December, 3, 12, 0)
	picked := Event{At: at(2026, time.December, 1, 18, 0), Status: PickedUp}

	// Nothing to go on yet.
	if e := EstimateDelivery(journey(), India, now, 300); e.Date != "" || e.Basis != "Not yet known" {
		t.Errorf("empty: %+v", e)
	}

	// Route distance from pickup: 700 km at 300 a day arrives on day three.
	c := journey(picked)
	c.DistanceKm = 700
	if e := EstimateDelivery(c, India, now, 300); e.Date != "2026-12-03" || !strings.Contains(e.Basis, "700 km route") {
		t.Errorf("distance: %+v", e)
	}

	// A promise beats a distance estimate.
	c.PromisedBy = "2026-12-05"
	if e := EstimateDelivery(c, India, now, 300); e.Date != "2026-12-05" {
		t.Errorf("promise: %+v", e)
	}

	// Kilometres left beat the promise, and run from the day they were sent.
	c.Events = append(c.Events, Event{At: at(2026, time.December, 3, 8, 0), Status: InTransit, RemainingKm: 240})
	if e := EstimateDelivery(c, India, now, 300); e.Date != "2026-12-03" || e.LateVsPromise {
		t.Errorf("km left: %+v", e)
	}

	// A stated date beats an older km figure …
	c.Events = append(c.Events, Event{At: at(2026, time.December, 3, 10, 0), Status: Held, Note: "ghat closed", ETA: "2026-12-07"})
	e := EstimateDelivery(c, India, now, 300)
	if e.Date != "2026-12-07" || !e.LateVsPromise || e.Overdue {
		t.Errorf("stated date: %+v", e)
	}
	// … and a newer km figure beats an older stated date.
	c.Events = append(c.Events, Event{At: at(2026, time.December, 3, 11, 0), Status: InTransit, RemainingKm: 650})
	if e := EstimateDelivery(c, India, now, 300); e.Date != "2026-12-05" {
		t.Errorf("newer km: %+v", e)
	}
}

func TestEstimateOverdueAndEndStates(t *testing.T) {
	c := journey(Event{At: at(2026, time.December, 1, 18, 0), Status: InTransit, ETA: "2026-12-02"})
	if e := EstimateDelivery(c, India, at(2026, time.December, 3, 0, 30), 300); !e.Overdue {
		t.Errorf("should be overdue: %+v", e)
	}
	// 2 Dec 23:30 in India is still the 2nd: not overdue on the Indian clock.
	if e := EstimateDelivery(c, India, time.Date(2026, time.December, 2, 18, 0, 0, 0, time.UTC), 300); e.Overdue {
		t.Errorf("overdue on the wrong clock: %+v", e)
	}
	c.Events = append(c.Events, Event{At: at(2026, time.December, 4, 10, 0), Status: Delivered})
	if e := EstimateDelivery(c, India, at(2026, time.December, 9, 0, 0), 300); e.DeliveredOn != "2026-12-04" || e.Overdue || e.Date != "" {
		t.Errorf("delivered: %+v", e)
	}
	c.Cancelled = true
	if e := EstimateDelivery(c, India, at(2026, time.December, 9, 0, 0), 300); e.Basis != "Cancelled" {
		t.Errorf("cancelled: %+v", e)
	}
}

func TestBoardOrderAndFlags(t *testing.T) {
	b := New()
	b.Settings.StaleHours = 12
	now := at(2026, time.December, 1, 8, 0)
	quiet := bookOne(t, b, now)
	fine := bookOne(t, b, now)
	done := bookOne(t, b, now)
	notMoving := bookOne(t, b, now)
	apply := func(c Consignment, s Status, h int) {
		t.Helper()
		if _, err := b.Apply(c.Number, Update{Status: s, At: now.Add(time.Duration(h) * time.Hour)}, now.Add(40*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	apply(quiet, PickedUp, 1)
	apply(fine, PickedUp, 1)
	apply(fine, InTransit, 30)
	apply(done, Delivered, 20)
	_ = notMoving

	rows, counts := b.Board(now.Add(36 * time.Hour))
	if rows[0].Number != quiet.Number || len(rows[0].Flags) != 1 || !strings.HasPrefix(rows[0].Flags[0], "No update for 35 h") {
		t.Errorf("quiet truck not first: %+v", rows[0])
	}
	if rows[len(rows)-1].Number != done.Number {
		t.Errorf("delivered not last: %+v", rows)
	}
	for _, r := range rows {
		if r.Number == notMoving.Number && len(r.Flags) != 0 {
			t.Errorf("a booked-not-picked consignment is not stale: %+v", r)
		}
	}
	want := Counts{Open: 3, OnTheRoad: 2, Attention: 1, Delivered: 1, DeliveredOK: 1}
	if counts != want {
		t.Errorf("counts %+v, want %+v", counts, want)
	}
}

func TestRunDays(t *testing.T) {
	cases := []struct {
		km, perDay int
		want       string
	}{{1, 300, "2026-12-01"}, {300, 300, "2026-12-01"}, {301, 300, "2026-12-02"}, {1450, 350, "2026-12-05"}}
	for _, c := range cases {
		if got := runDays("2026-12-01", c.km, c.perDay); got != c.want {
			t.Errorf("%d km at %d: %s, want %s", c.km, c.perDay, got, c.want)
		}
	}
}

func TestDates(t *testing.T) {
	if d, err := ParseDate(" 2026-02-29 "); err == nil {
		t.Errorf("29 Feb 2026 accepted: %s", d)
	}
	if AddDays("2026-12-31", 1) != "2027-01-01" || DaysBetween("2026-12-01", "2026-12-08") != 7 {
		t.Error("date arithmetic")
	}
}
