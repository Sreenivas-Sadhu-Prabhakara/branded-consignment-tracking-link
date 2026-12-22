package track

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Book is the whole consignment book: the settings and every consignment
// ever booked. Consignments are never deleted — a consignment note is
// serially numbered, so a wrong one is cancelled with a reason and keeps its
// number, and the series has no holes to explain.
type Book struct {
	Settings     Settings      `json:"settings"`
	Consignments []Consignment `json:"consignments"`
}

// New is an empty book with default settings.
func New() *Book { return &Book{Settings: DefaultSettings(), Consignments: []Consignment{}} }

// Normalise repairs a loaded book: defaults for missing settings, non-nil
// slices, timelines in time order.
func (b *Book) Normalise() {
	b.Settings.Normalise()
	if b.Consignments == nil {
		b.Consignments = []Consignment{}
	}
	for i := range b.Consignments {
		c := &b.Consignments[i]
		if c.Events == nil {
			c.Events = []Event{}
		}
		sort.SliceStable(c.Events, func(x, y int) bool { return c.Events[x].At.Before(c.Events[y].At) })
	}
}

const maxText = 200

var (
	phonePattern = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{5,19}$`)
	// An e-way bill number has 12 digits up to 31 December 2026. GSTN advisory
	// 687 of 4 November 2026 proposes 14 from 1 January 2027. Both pass on any
	// date: 12-digit bills can still be running after the change.
	// https://www.caalley.com/gst26/gst_advisory1104.pdf
	eWayBillPattern = regexp.MustCompile(`^([0-9]{12}|[0-9]{14})$`)
)

// clean trims every free-text field of the booking and refuses anything that
// is missing or too long. It returns warnings for particulars a consignment
// note ought to carry but which the owner may not have yet.
func (c *Consignment) clean(m Market) ([]string, error) {
	fields := []*string{
		&c.Consignor.Name, &c.Consignor.City, &c.Consignor.Phone, &c.Consignor.TaxID,
		&c.Consignee.Name, &c.Consignee.City, &c.Consignee.Phone, &c.Consignee.TaxID,
		&c.Origin, &c.Destination, &c.Vehicle, &c.DriverName, &c.DriverPhone,
		&c.Goods, &c.TaxPayer, &c.EWayBill, &c.DRNumber, &c.InvoiceRef,
	}
	for _, f := range fields {
		*f = strings.Join(strings.Fields(*f), " ")
		if len(*f) > maxText {
			return nil, fmt.Errorf("one of the fields is longer than %d characters", maxText)
		}
	}
	c.Vehicle = strings.ToUpper(c.Vehicle)
	c.TaxPayer = strings.ToLower(c.TaxPayer)

	required := []struct{ value, name string }{
		{c.Consignor.Name, "the consignor's name"},
		{c.Consignee.Name, "the consignee's name"},
		{c.Origin, "the place of origin"},
		{c.Destination, "the destination"},
		{c.Goods, "a description of the goods"},
	}
	for _, r := range required {
		if r.value == "" {
			return nil, fmt.Errorf("a consignment note needs %s", r.name)
		}
	}
	for _, p := range []struct{ value, name string }{
		{c.Consignor.Phone, "consignor's phone"}, {c.Consignee.Phone, "consignee's phone"}, {c.DriverPhone, "driver's phone"},
	} {
		if p.value != "" && !phonePattern.MatchString(p.value) {
			return nil, fmt.Errorf("the %s %q is not a phone number", p.name, p.value)
		}
	}
	if c.Packages < 0 || c.Packages > 1_000_000 {
		return nil, fmt.Errorf("the number of packages must be between 0 and 1,000,000")
	}
	if c.WeightKg < 0 || c.WeightKg > 1_000_000 {
		return nil, fmt.Errorf("the weight must be between 0 and 1,000,000 kg")
	}
	if c.DistanceKm < 0 || c.DistanceKm > 10_000 {
		return nil, fmt.Errorf("the route distance must be between 0 and 10,000 km")
	}
	switch c.TaxPayer {
	case "", "consignor", "consignee", "gta":
	default:
		return nil, fmt.Errorf("who pays GST on the freight must be consignor, consignee or gta, not %q", c.TaxPayer)
	}
	promised, err := ParseDate(c.PromisedBy)
	if err != nil {
		return nil, err
	}
	c.PromisedBy = promised
	if promised != "" && !c.BookedAt.IsZero() && promised < DateOf(c.BookedAt, m) {
		return nil, fmt.Errorf("the promised delivery date %s is before the booking date", promised)
	}

	var warnings []string
	if m == India {
		if c.Vehicle == "" {
			warnings = append(warnings, "A GTA consignment note carries the registration number of the goods carriage — add the vehicle number once it is assigned.")
		}
		if c.TaxPayer == "" {
			warnings = append(warnings, "A GTA consignment note states who is liable to pay tax on the freight — consignor, consignee or the GTA.")
		}
		if c.EWayBill != "" && !eWayBillPattern.MatchString(strings.ReplaceAll(c.EWayBill, " ", "")) {
			warnings = append(warnings, "An e-way bill number has 12 digits, or 14 from 1 January 2027 — check "+c.EWayBill+".")
		}
	}
	return warnings, nil
}

// numberFor builds the next free LR number for an instant, e.g. LR/2026-27/0042.
func (b *Book) numberFor(at time.Time) (number, series string, serial int) {
	s := b.Settings
	switch s.Series {
	case SeriesFinancialYear:
		series = FinancialYear(at, s.Market)
	case SeriesCalendarYear:
		series = strconv.Itoa(at.In(s.Market.Zone()).Year())
	}
	head := s.Prefix + "/"
	if series != "" {
		head += series + "/"
	}
	for _, c := range b.Consignments {
		if c.Series == series && c.Serial > serial && strings.HasPrefix(c.Number, head) {
			serial = c.Serial
		}
	}
	for {
		serial++
		number = fmt.Sprintf("%s%04d", head, serial)
		if _, ok := b.index(number); !ok {
			return number, series, serial
		}
	}
}

func (b *Book) index(number string) (int, bool) {
	for i, c := range b.Consignments {
		if strings.EqualFold(c.Number, strings.TrimSpace(number)) {
			return i, true
		}
	}
	return -1, false
}

// Find returns the consignment with exactly this number.
func (b *Book) Find(number string) (Consignment, bool) {
	i, ok := b.index(number)
	if !ok {
		return Consignment{}, false
	}
	return b.Consignments[i], true
}

// NewToken is 120 random bits in lower-case base32: long enough that nobody
// guesses another customer's link, short enough to send in a text.
func NewToken() string {
	raw := make([]byte, 15)
	if _, err := rand.Read(raw); err != nil {
		panic("track: the system random source failed: " + err.Error())
	}
	return strings.ToLower(base32.StdEncoding.EncodeToString(raw))
}

// Book adds a consignment. The number is the next in the series unless in
// carries one (from a pre-printed LR book), which must then be unused.
func (b *Book) Book(in Consignment, now time.Time) (Consignment, []string, error) {
	c := in
	if c.BookedAt.IsZero() {
		c.BookedAt = now
	}
	if c.BookedAt.After(now.Add(10 * time.Minute)) {
		return Consignment{}, nil, fmt.Errorf("a consignment cannot be booked in the future")
	}
	warnings, err := c.clean(b.Settings.Market)
	if err != nil {
		return Consignment{}, nil, err
	}
	c.Number = strings.TrimSpace(c.Number)
	if c.Number != "" {
		if len(c.Number) > 40 {
			return Consignment{}, nil, fmt.Errorf("an LR number is at most 40 characters")
		}
		if _, taken := b.index(c.Number); taken {
			return Consignment{}, nil, fmt.Errorf("LR number %s is already in the book", c.Number)
		}
		c.Series, c.Serial = "", 0
	} else {
		c.Number, c.Series, c.Serial = b.numberFor(c.BookedAt)
	}
	c.PublicToken, c.UpdateToken = NewToken(), NewToken()
	c.Events = []Event{{At: c.BookedAt, Status: Booked, Place: c.Origin, Source: "office"}}
	c.Cancelled, c.CancelReason = false, ""
	b.Consignments = append(b.Consignments, c)
	return c, warnings, nil
}

// Edit changes the particulars of a booking. The number, the tokens, the
// timeline and the booking time stay as they are.
func (b *Book) Edit(number string, in Consignment) (Consignment, []string, error) {
	i, ok := b.index(number)
	if !ok {
		return Consignment{}, nil, fmt.Errorf("no consignment %s in the book", number)
	}
	old := b.Consignments[i]
	if old.Cancelled {
		return Consignment{}, nil, fmt.Errorf("%s is cancelled and can no longer be edited", old.Number)
	}
	c := in
	c.Number, c.Series, c.Serial, c.BookedAt = old.Number, old.Series, old.Serial, old.BookedAt
	c.PublicToken, c.UpdateToken, c.Events = old.PublicToken, old.UpdateToken, old.Events
	warnings, err := c.clean(b.Settings.Market)
	if err != nil {
		return Consignment{}, nil, err
	}
	b.Consignments[i] = c
	return c, warnings, nil
}

// Update is one status change as it arrives from the office, the driver's
// form or a WhatsApp reply.
type Update struct {
	Status      Status    `json:"status"`
	Place       string    `json:"place"`
	Note        string    `json:"note"`
	ETA         string    `json:"eta"`
	RemainingKm int       `json:"remainingKm"`
	At          time.Time `json:"at"`
	Source      string    `json:"source"`
	By          string    `json:"by"`
}

// CheckMove says whether a consignment may go from its present state to
// status s. The journey only goes forward; a hold can come at any point and
// the next update after it carries on from where the truck had got to.
func CheckMove(c Consignment, s Status) error {
	if c.Cancelled {
		return fmt.Errorf("%s is cancelled", c.Number)
	}
	current := c.Current()
	if current.Terminal() {
		return fmt.Errorf("%s is already %s", c.Number, strings.ToLower(current.Label()))
	}
	if !s.Valid() {
		return fmt.Errorf("%q is not a status", s)
	}
	if s == Booked {
		return fmt.Errorf("booked is set when the consignment is booked, not sent as an update")
	}
	if s == Held || s == Returned {
		return nil
	}
	if reached := c.progress(); s.rank() < reached.rank() {
		return fmt.Errorf("%s has already reached %q and cannot go back to %q",
			c.Number, strings.ToLower(reached.Label()), strings.ToLower(s.Label()))
	}
	return nil
}

// Apply records an update on the consignment with this number.
func (b *Book) Apply(number string, u Update, now time.Time) (Consignment, error) {
	i, ok := b.index(number)
	if !ok {
		return Consignment{}, fmt.Errorf("no consignment %s in the book", number)
	}
	c := b.Consignments[i]
	if err := CheckMove(c, u.Status); err != nil {
		return Consignment{}, err
	}
	u.Place = strings.Join(strings.Fields(u.Place), " ")
	u.Note = strings.Join(strings.Fields(u.Note), " ")
	u.By = strings.Join(strings.Fields(u.By), " ")
	if len(u.Place) > maxText || len(u.Note) > maxText || len(u.By) > 80 {
		return Consignment{}, fmt.Errorf("keep the place and note under %d characters", maxText)
	}
	if u.Status == Held && u.Note == "" {
		return Consignment{}, fmt.Errorf("say why the consignment is on hold — the customer sees the reason")
	}
	if u.At.IsZero() {
		u.At = now
	}
	if u.At.After(now.Add(10 * time.Minute)) {
		return Consignment{}, fmt.Errorf("an update cannot be dated in the future")
	}
	if last := c.Last(); u.At.Before(last.At) {
		return Consignment{}, fmt.Errorf("this update (%s) is older than the last one recorded (%s); enter updates in the order they happened",
			u.At.In(b.Settings.Market.Zone()).Format("02 Jan 15:04"), last.At.In(b.Settings.Market.Zone()).Format("02 Jan 15:04"))
	}
	eta, err := ParseDate(u.ETA)
	if err != nil {
		return Consignment{}, err
	}
	if eta != "" && eta < DateOf(u.At, b.Settings.Market) {
		return Consignment{}, fmt.Errorf("the expected delivery date %s has already passed", eta)
	}
	if u.RemainingKm < 0 || u.RemainingKm > 10_000 {
		return Consignment{}, fmt.Errorf("kilometres left must be between 0 and 10,000")
	}
	switch u.Source {
	case "office", "form", "whatsapp":
	case "":
		u.Source = "office"
	default:
		return Consignment{}, fmt.Errorf("%q is not an update source", u.Source)
	}

	c.Events = append(append([]Event{}, c.Events...), Event{
		At: u.At, Status: u.Status, Place: u.Place, Note: u.Note,
		ETA: eta, RemainingKm: u.RemainingKm, Source: u.Source, By: u.By,
	})
	b.Consignments[i] = c
	return c, nil
}

// Cancel withdraws a booking. It keeps its number, and its tracking page
// says it was cancelled.
func (b *Book) Cancel(number, reason string) (Consignment, error) {
	i, ok := b.index(number)
	if !ok {
		return Consignment{}, fmt.Errorf("no consignment %s in the book", number)
	}
	c := b.Consignments[i]
	reason = strings.Join(strings.Fields(reason), " ")
	switch {
	case c.Cancelled:
		return Consignment{}, fmt.Errorf("%s is already cancelled", c.Number)
	case c.Current().Terminal():
		return Consignment{}, fmt.Errorf("%s is already %s and cannot be cancelled", c.Number, strings.ToLower(c.Current().Label()))
	case reason == "" || len(reason) > maxText:
		return Consignment{}, fmt.Errorf("give a short reason for cancelling — the LR number stays in the book")
	}
	c.Cancelled, c.CancelReason = true, reason
	b.Consignments[i] = c
	return c, nil
}

// Rotate replaces the public or the update token, killing the old link —
// for a link forwarded to the wrong person or a driver who has left.
func (b *Book) Rotate(number, which string) (Consignment, error) {
	i, ok := b.index(number)
	if !ok {
		return Consignment{}, fmt.Errorf("no consignment %s in the book", number)
	}
	switch which {
	case "public":
		b.Consignments[i].PublicToken = NewToken()
	case "update":
		b.Consignments[i].UpdateToken = NewToken()
	default:
		return Consignment{}, fmt.Errorf("which link: public or update, not %q", which)
	}
	return b.Consignments[i], nil
}

// ByPublicToken finds the consignment a customer's link points at.
func (b *Book) ByPublicToken(token string) (Consignment, bool) {
	return b.byToken(token, func(c Consignment) string { return c.PublicToken })
}

// ByUpdateToken finds the consignment a driver's update link points at.
func (b *Book) ByUpdateToken(token string) (Consignment, bool) {
	return b.byToken(token, func(c Consignment) string { return c.UpdateToken })
}

func (b *Book) byToken(token string, pick func(Consignment) string) (Consignment, bool) {
	if len(token) < 20 {
		return Consignment{}, false
	}
	for _, c := range b.Consignments {
		if pick(c) == token {
			return c, true
		}
	}
	return Consignment{}, false
}

var trailingDigits = regexp.MustCompile(`(\d+)$`)

// Resolve turns what a driver types — the full LR number, or just its
// running number "42" or "LR-42" — into one consignment. A bare running
// number can match one LR in each year's series; the open one wins, and if
// more than one is open the driver has to send the full number.
func (b *Book) Resolve(ref string) (Consignment, error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "#")
	if ref == "" {
		return Consignment{}, fmt.Errorf("no LR number given")
	}
	if c, ok := b.Find(ref); ok {
		return c, nil
	}
	m := trailingDigits.FindStringSubmatch(ref)
	if m == nil {
		return Consignment{}, fmt.Errorf("no consignment %s in the book", ref)
	}
	serial, err := strconv.Atoi(m[1])
	if err != nil || serial == 0 {
		return Consignment{}, fmt.Errorf("no consignment %s in the book", ref)
	}
	var all, open []Consignment
	for _, c := range b.Consignments {
		if c.Serial == serial {
			all = append(all, c)
			if !c.Cancelled && !c.Current().Terminal() {
				open = append(open, c)
			}
		}
	}
	switch {
	case len(open) == 1:
		return open[0], nil
	case len(open) > 1:
		names := make([]string, len(open))
		for i, c := range open {
			names[i] = c.Number
		}
		return Consignment{}, fmt.Errorf("%s matches %s — send the full LR number", ref, strings.Join(names, " and "))
	case len(all) == 1:
		return all[0], nil
	case len(all) > 1:
		return Consignment{}, fmt.Errorf("%s matches more than one closed consignment — send the full LR number", ref)
	}
	return Consignment{}, fmt.Errorf("no consignment %s in the book", ref)
}
