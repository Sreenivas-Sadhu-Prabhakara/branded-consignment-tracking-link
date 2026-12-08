package track

import (
	"fmt"
	"sort"
	"time"
)

// Estimate is the expected delivery date and how it was arrived at. The
// customer sees the basis too, because "expected 12 Dec (driver's estimate)"
// and "expected 12 Dec (worked out from distance)" deserve different trust.
type Estimate struct {
	// Date is YYYY-MM-DD, or empty when there is nothing to estimate from.
	Date  string `json:"date"`
	Basis string `json:"basis"`
	// Overdue: the date has passed and the consignment is still on the road.
	Overdue bool `json:"overdue"`
	// LateVsPromise: the estimate is later than the date promised at booking.
	LateVsPromise bool `json:"lateVsPromise"`
	// DeliveredOn is set once delivered, instead of an estimate.
	DeliveredOn string `json:"deliveredOn,omitempty"`
}

// EstimateDelivery works out when a consignment should arrive, on the
// market's calendar. In order of trust:
//
//  1. a date the driver or office gave with the latest update that gave one;
//  2. kilometres left at the latest update that said so, at kmPerDay;
//  3. the date promised at booking;
//  4. the route distance from pickup, at kmPerDay.
//
// The latest update carrying a date or a distance wins over older ones, so a
// driver's fresh "240 km left" replaces yesterday's ETA.
func EstimateDelivery(c Consignment, m Market, now time.Time, kmPerDay int) Estimate {
	if kmPerDay <= 0 {
		kmPerDay = DefaultKmPerDay
	}
	var e Estimate
	if c.Cancelled {
		e.Basis = "Cancelled"
		return e
	}
	if at, ok := c.firstAt(Delivered); ok {
		e.DeliveredOn = DateOf(at, m)
		e.Basis = "Delivered"
		return e
	}
	if c.Current() == Returned {
		e.Basis = "Returned to sender"
		return e
	}

	for i := len(c.Events) - 1; i >= 0 && e.Date == ""; i-- {
		ev := c.Events[i]
		switch {
		case ev.ETA != "":
			e.Date = ev.ETA
			e.Basis = fmt.Sprintf("Expected date given with the update of %s", ev.At.In(m.Zone()).Format("2 Jan 15:04"))
		case ev.RemainingKm > 0:
			e.Date = runDays(DateOf(ev.At, m), ev.RemainingKm, kmPerDay)
			e.Basis = fmt.Sprintf("Worked out from %d km left on %s at about %d km a day",
				ev.RemainingKm, ev.At.In(m.Zone()).Format("2 Jan"), kmPerDay)
		}
	}
	if e.Date == "" && c.PromisedBy != "" {
		e.Date, e.Basis = c.PromisedBy, "Delivery date promised at booking"
	}
	if e.Date == "" && c.DistanceKm > 0 {
		if at, ok := c.firstAt(PickedUp); ok {
			e.Date = runDays(DateOf(at, m), c.DistanceKm, kmPerDay)
			e.Basis = fmt.Sprintf("Worked out from the %d km route at about %d km a day from pickup", c.DistanceKm, kmPerDay)
		}
	}
	if e.Date == "" {
		e.Basis = "Not yet known"
		return e
	}
	e.Overdue = e.Date < DateOf(now, m)
	e.LateVsPromise = c.PromisedBy != "" && e.Date > c.PromisedBy
	return e
}

// runDays is the day a truck starting on date with km to go arrives, if it
// covers kmPerDay a day counting the day it starts: 240 km at 300 a day
// arrives the same day, 700 km arrives on the third day.
func runDays(date string, km, kmPerDay int) string {
	return AddDays(date, ceilDiv(km, kmPerDay)-1)
}

// Row is one line of the office board.
type Row struct {
	Number      string   `json:"number"`
	Status      Status   `json:"status"`
	StatusLabel string   `json:"statusLabel"`
	Origin      string   `json:"origin"`
	Destination string   `json:"destination"`
	Consignee   string   `json:"consignee"`
	Vehicle     string   `json:"vehicle"`
	BookedOn    string   `json:"bookedOn"`
	LastAt      string   `json:"lastAt"`
	LastPlace   string   `json:"lastPlace"`
	HoursQuiet  int      `json:"hoursQuiet"`
	ETA         Estimate `json:"eta"`
	Cancelled   bool     `json:"cancelled"`
	// Flags are what the office should look at: overdue, late against the
	// promise, on hold, no update for too long.
	Flags []string `json:"flags"`
	open  bool
}

// Counts summarise the board.
type Counts struct {
	Open        int `json:"open"`
	OnTheRoad   int `json:"onTheRoad"`
	Attention   int `json:"attention"`
	Delivered   int `json:"delivered"`
	DeliveredOK int `json:"deliveredOnTime"`
	Cancelled   int `json:"cancelled"`
}

// Board lists every consignment, the ones needing attention first, then the
// rest of the open ones, then the closed ones, newest first within each.
func (b *Book) Board(now time.Time) ([]Row, Counts) {
	s := b.Settings
	rows := make([]Row, 0, len(b.Consignments))
	var counts Counts
	for _, c := range b.Consignments {
		last := c.Last()
		r := Row{
			Number: c.Number, Status: c.Current(), StatusLabel: c.Current().Label(),
			Origin: c.Origin, Destination: c.Destination, Consignee: c.Consignee.Name,
			Vehicle: c.Vehicle, BookedOn: DateOf(c.BookedAt, s.Market),
			LastAt:     last.At.In(s.Market.Zone()).Format("2006-01-02 15:04"),
			LastPlace:  last.Place,
			HoursQuiet: int(now.Sub(last.At).Hours()),
			ETA:        EstimateDelivery(c, s.Market, now, s.KmPerDay),
			Cancelled:  c.Cancelled,
			Flags:      []string{},
		}
		switch {
		case c.Cancelled:
			counts.Cancelled++
			r.StatusLabel = "Cancelled"
		case r.Status == Delivered:
			counts.Delivered++
			if c.PromisedBy == "" || r.ETA.DeliveredOn <= c.PromisedBy {
				counts.DeliveredOK++
			}
		case r.Status == Returned:
		default:
			r.open = true
			counts.Open++
			if c.progress().rank() >= PickedUp.rank() {
				counts.OnTheRoad++
				if r.HoursQuiet >= s.StaleHours {
					r.Flags = append(r.Flags, fmt.Sprintf("No update for %d h", r.HoursQuiet))
				}
			}
			if r.ETA.Overdue {
				r.Flags = append(r.Flags, "Past expected date")
			} else if r.ETA.LateVsPromise {
				r.Flags = append(r.Flags, "Later than promised")
			}
			if r.Status == Held {
				r.Flags = append(r.Flags, "On hold")
			}
			if len(r.Flags) > 0 {
				counts.Attention++
			}
		}
		rows = append(rows, r)
	}
	group := func(r Row) int {
		switch {
		case r.open && len(r.Flags) > 0:
			return 0
		case r.open:
			return 1
		}
		return 2
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if gi, gj := group(rows[i]), group(rows[j]); gi != gj {
			return gi < gj
		}
		return rows[i].BookedOn > rows[j].BookedOn
	})
	return rows, counts
}

// SeriesSummary is the audit view of one numbering series: a consignment
// note is serially numbered, so the office should be able to show that the
// line runs unbroken and account for every cancelled number in it.
type SeriesSummary struct {
	Series    string   `json:"series"`
	First     int      `json:"first"`
	Last      int      `json:"last"`
	Count     int      `json:"count"`
	Missing   []int    `json:"missing"`
	Cancelled []string `json:"cancelled"`
}

// Series summarises every numbering series in the book. Numbers typed in by
// hand from a pre-printed book are grouped under "manual".
func (b *Book) Series() []SeriesSummary {
	bySeries := map[string]*SeriesSummary{}
	seen := map[string]map[int]bool{}
	var order []string
	for _, c := range b.Consignments {
		key := c.Series
		if c.Serial == 0 {
			key = "manual"
		}
		s, ok := bySeries[key]
		if !ok {
			s = &SeriesSummary{Series: key, Missing: []int{}, Cancelled: []string{}}
			bySeries[key], seen[key] = s, map[int]bool{}
			order = append(order, key)
		}
		s.Count++
		if c.Cancelled {
			s.Cancelled = append(s.Cancelled, c.Number)
		}
		if c.Serial > 0 {
			seen[key][c.Serial] = true
			if s.First == 0 || c.Serial < s.First {
				s.First = c.Serial
			}
			if c.Serial > s.Last {
				s.Last = c.Serial
			}
		}
	}
	out := make([]SeriesSummary, 0, len(order))
	for _, key := range order {
		s := bySeries[key]
		for n := 1; n <= s.Last; n++ {
			if !seen[key][n] {
				s.Missing = append(s.Missing, n)
			}
		}
		out = append(out, *s)
	}
	return out
}
