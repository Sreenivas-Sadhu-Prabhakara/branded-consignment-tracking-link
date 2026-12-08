// Package track holds the consignment book of a small transporter: serially
// numbered consignment notes (lorry receipts), the status updates a driver or
// the office sends in, the estimated arrival worked out from them, and the
// trimmed-down public view a customer sees behind a tracking link.
//
// Everything here is pure: no network, no files, no clock. The caller passes
// "now" in, so every rule is tested against fixed dates.
package track

import (
	"fmt"
	"strings"
	"time"
)

// Market is the country the transporter books in. It decides the clock the
// timeline is shown in, the series an LR number restarts on, the way a
// day/month date is read, and which tax reference a note carries.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// ParseMarket accepts IN or PH in any case.
func ParseMarket(raw string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(raw))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("%q is not a market: use IN or PH", raw)
}

// Zone is the market's civil clock. Both countries keep one time zone and no
// daylight saving, so a fixed offset is exact and the binary needs no tzdata.
func (m Market) Zone() *time.Location {
	if m == Philippines {
		return time.FixedZone("PHT", 8*60*60)
	}
	return time.FixedZone("IST", 5*60*60+30*60)
}

// DayFirst reports whether a short date like 03/04 means 3 April. India writes
// day first; the Philippines, like the United States, writes month first, and
// WhatsApp exports dates in the phone's own order.
func (m Market) DayFirst() bool { return m != Philippines }

// Status is one step of a consignment's journey.
type Status string

const (
	Booked         Status = "booked"
	PickedUp       Status = "picked_up"
	InTransit      Status = "in_transit"
	AtHub          Status = "at_hub"
	OutForDelivery Status = "out_for_delivery"
	Delivered      Status = "delivered"
	Held           Status = "held"
	Returned       Status = "returned"
)

// AllStatuses lists the statuses in journey order, with the two off-path ones
// (held, returned) last. Booked is set by booking and never sent as an update.
func AllStatuses() []Status {
	return []Status{Booked, PickedUp, InTransit, AtHub, OutForDelivery, Delivered, Held, Returned}
}

// rank orders the forward journey. Held has no rank: it is a pause that can
// happen anywhere and does not move the consignment forward or back. In
// transit and at a hub share a rank because a truck goes hub to road to hub.
func (s Status) rank() int {
	switch s {
	case Booked:
		return 0
	case PickedUp:
		return 1
	case InTransit, AtHub:
		return 2
	case OutForDelivery:
		return 3
	case Delivered, Returned:
		return 4
	}
	return -1
}

// Valid reports whether s is one of the known statuses.
func (s Status) Valid() bool { return s.rank() >= 0 || s == Held }

// Terminal statuses end the journey; no update is accepted after one.
func (s Status) Terminal() bool { return s == Delivered || s == Returned }

// Label is the customer-facing wording.
func (s Status) Label() string {
	switch s {
	case Booked:
		return "Booked"
	case PickedUp:
		return "Picked up"
	case InTransit:
		return "In transit"
	case AtHub:
		return "Reached hub"
	case OutForDelivery:
		return "Out for delivery"
	case Delivered:
		return "Delivered"
	case Held:
		return "On hold"
	case Returned:
		return "Returned to sender"
	}
	return string(s)
}

// ParseStatus accepts the stored code ("in_transit") or its label.
func ParseStatus(raw string) (Status, error) {
	key := strings.ToLower(strings.TrimSpace(raw))
	for _, s := range AllStatuses() {
		if key == string(s) || key == strings.ToLower(s.Label()) {
			return s, nil
		}
	}
	return "", fmt.Errorf("%q is not a status", raw)
}

// Party is a consignor or consignee as the consignment note records them.
type Party struct {
	Name  string `json:"name"`
	City  string `json:"city"`
	Phone string `json:"phone"`
	// TaxID is the GSTIN in India or the TIN in the Philippines, if the party
	// has one. It is recorded, never checked against any registry.
	TaxID string `json:"taxId"`
}

// Event is one status update on the timeline.
type Event struct {
	At     time.Time `json:"at"`
	Status Status    `json:"status"`
	// Place and Note are shown to the customer on the tracking page.
	Place string `json:"place,omitempty"`
	Note  string `json:"note,omitempty"`
	// ETA is a delivery date the sender gave with this update, YYYY-MM-DD.
	ETA string `json:"eta,omitempty"`
	// RemainingKm is the distance still to go, if the driver said so.
	RemainingKm int `json:"remainingKm,omitempty"`
	// Source says how the update came in: office, form or whatsapp.
	Source string `json:"source"`
	// By is who sent it, when known (the WhatsApp sender's name).
	By string `json:"by,omitempty"`
}

// Consignment is one consignment note and its journey.
type Consignment struct {
	Number string `json:"number"`
	Series string `json:"series"`
	// Serial is the running number within Series; zero for a number the
	// owner typed in from a pre-printed book.
	Serial   int       `json:"serial"`
	BookedAt time.Time `json:"bookedAt"`

	Consignor   Party  `json:"consignor"`
	Consignee   Party  `json:"consignee"`
	Origin      string `json:"origin"`
	Destination string `json:"destination"`

	Vehicle     string `json:"vehicle"`
	DriverName  string `json:"driverName"`
	DriverPhone string `json:"driverPhone"`

	Goods    string `json:"goods"`
	Packages int    `json:"packages"`
	// WeightKg is the declared weight in whole kilograms.
	WeightKg int `json:"weightKg"`

	// TaxPayer is who pays GST on the freight, as an Indian GTA consignment
	// note must state: consignor, consignee or gta.
	TaxPayer string `json:"taxPayer,omitempty"`
	// EWayBill is the e-way bill number the goods move under (India).
	EWayBill string `json:"eWayBill,omitempty"`
	// DRNumber is the BIR-registered delivery receipt number (Philippines).
	DRNumber   string `json:"drNumber,omitempty"`
	InvoiceRef string `json:"invoiceRef,omitempty"`

	DistanceKm int `json:"distanceKm,omitempty"`
	// PromisedBy is the delivery date promised at booking, YYYY-MM-DD.
	PromisedBy string `json:"promisedBy,omitempty"`

	PublicToken string `json:"publicToken"`
	UpdateToken string `json:"updateToken"`

	Events []Event `json:"events"`

	Cancelled    bool   `json:"cancelled,omitempty"`
	CancelReason string `json:"cancelReason,omitempty"`
}

// Current is the latest status on the timeline.
func (c Consignment) Current() Status {
	if len(c.Events) == 0 {
		return Booked
	}
	return c.Events[len(c.Events)-1].Status
}

// progress is the furthest forward status reached, ignoring holds.
func (c Consignment) progress() Status {
	best := Booked
	for _, e := range c.Events {
		if e.Status.rank() > best.rank() {
			best = e.Status
		}
	}
	return best
}

// Last is the latest event; Booked at booking time if none.
func (c Consignment) Last() Event {
	if len(c.Events) == 0 {
		return Event{At: c.BookedAt, Status: Booked, Source: "office"}
	}
	return c.Events[len(c.Events)-1]
}

// firstAt returns when the consignment first reached status s.
func (c Consignment) firstAt(s Status) (time.Time, bool) {
	for _, e := range c.Events {
		if e.Status == s {
			return e.At, true
		}
	}
	return time.Time{}, false
}
