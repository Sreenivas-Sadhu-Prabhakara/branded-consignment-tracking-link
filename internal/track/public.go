package track

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

// PublicView is everything the customer's tracking page shows, and nothing
// more. It is built by choosing fields in, never by blanking them out, so a
// field added to Consignment later cannot leak onto the page by accident:
// no phone numbers, no tax IDs, no e-way bill or invoice, no addresses
// beyond the city, and the consignee's name cut to a first name and initials.
type PublicView struct {
	Business    string       `json:"business"`
	Tagline     string       `json:"tagline"`
	Phone       string       `json:"phone"`
	WhatsAppURL string       `json:"whatsAppUrl"`
	Number      string       `json:"number"`
	Origin      string       `json:"origin"`
	Destination string       `json:"destination"`
	Consignee   string       `json:"consignee"`
	Packages    int          `json:"packages"`
	BookedOn    string       `json:"bookedOn"`
	Status      Status       `json:"status"`
	StatusLabel string       `json:"statusLabel"`
	Headline    string       `json:"headline"`
	ETA         Estimate     `json:"eta"`
	ETAText     string       `json:"etaText"`
	Steps       []PublicStep `json:"steps"`
	Events      []PublicItem `json:"events"`
	Cancelled   bool         `json:"cancelled"`
	UpdatedAt   string       `json:"updatedAt"`
}

// PublicStep is one dot of the progress bar.
type PublicStep struct {
	Label string `json:"label"`
	State string `json:"state"` // done, current or todo
}

// PublicItem is one line of the timeline, newest first.
type PublicItem struct {
	When  string `json:"when"`
	Label string `json:"label"`
	Place string `json:"place"`
	Note  string `json:"note"`
	Alert bool   `json:"alert"`
}

// MaskName keeps a first name and the initials of the rest: "Ramesh Kumar
// Patil" becomes "Ramesh K. P." — enough for the right customer to recognise
// their own shipment, not enough to identify them from a forwarded link.
func MaskName(name string) string {
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return ""
	}
	out := []string{parts[0]}
	for _, p := range parts[1:] {
		r := []rune(p)
		out = append(out, strings.ToUpper(string(r[0]))+".")
	}
	return strings.Join(out, " ")
}

// longDate prints 2026-12-12 as "Sat 12 Dec".
func longDate(date string) string {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return t.Format("Mon 2 Jan")
}

// Public builds the customer's view of c.
func Public(c Consignment, s Settings, now time.Time) PublicView {
	m := s.Market
	v := PublicView{
		Business: s.BusinessName, Tagline: s.Tagline, Phone: s.Phone,
		Number: c.Number, Origin: c.Origin, Destination: c.Destination,
		Consignee: MaskName(c.Consignee.Name), Packages: c.Packages,
		BookedOn: longDate(DateOf(c.BookedAt, m)),
		Status:   c.Current(), StatusLabel: c.Current().Label(),
		ETA:       EstimateDelivery(c, m, now, s.KmPerDay),
		Cancelled: c.Cancelled,
		UpdatedAt: c.Last().At.In(m.Zone()).Format("2 Jan 2006, 15:04"),
		Steps:     []PublicStep{},
		Events:    []PublicItem{},
	}
	if s.WhatsApp != "" {
		v.WhatsAppURL = WhatsAppURL(s.WhatsApp, m, "Hello, I am asking about consignment "+c.Number+".")
	}

	last := c.Last()
	switch {
	case c.Cancelled:
		v.StatusLabel, v.Headline = "Cancelled", "This booking was cancelled. Please contact "+s.BusinessName+"."
	case v.Status == Delivered:
		v.Headline = "Delivered on " + longDate(v.ETA.DeliveredOn)
	case v.Status == Returned:
		v.Headline = "Returned to the sender"
	case v.Status == Held:
		v.Headline = "On hold: " + last.Note
	default:
		v.Headline = v.StatusLabel
		if last.Place != "" && v.Status != Booked {
			v.Headline += " · " + last.Place
		}
	}
	switch {
	case c.Cancelled || v.ETA.DeliveredOn != "" || v.Status == Returned:
	case v.ETA.Date == "":
		v.ETAText = "Delivery date will show here once the truck is on its way."
	case v.ETA.Overdue:
		v.ETAText = "Expected " + longDate(v.ETA.Date) + " — running late, please call us for the latest."
	default:
		v.ETAText = "Expected " + longDate(v.ETA.Date)
	}

	if !c.Cancelled && v.Status != Returned {
		reached := c.progress().rank()
		for _, st := range []Status{Booked, PickedUp, InTransit, OutForDelivery, Delivered} {
			state := "todo"
			switch {
			case st.rank() < reached || (st == Delivered && reached == Delivered.rank()):
				state = "done"
			case st.rank() == reached:
				state = "current"
			}
			v.Steps = append(v.Steps, PublicStep{Label: st.Label(), State: state})
		}
	}

	for i := len(c.Events) - 1; i >= 0; i-- {
		e := c.Events[i]
		v.Events = append(v.Events, PublicItem{
			When:  e.At.In(m.Zone()).Format("Mon 2 Jan, 15:04"),
			Label: e.Status.Label(), Place: e.Place, Note: e.Note,
			Alert: e.Status == Held || e.Status == Returned,
		})
	}
	return v
}

// WhatsAppDigits turns a phone number as typed into the international digits
// a wa.me link needs. A ten-digit Indian mobile gets 91 in front; a
// Philippine 09xx… mobile becomes 639xx…. Anything that already has a
// country code is left as it is. It returns "" for something that is not a
// phone number.
func WhatsAppDigits(phone string, m Market) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	switch {
	case len(d) < 7 || len(d) > 15:
		return ""
	case m == India && len(d) == 10:
		return "91" + d
	case m == India && len(d) == 11 && d[0] == '0':
		return "91" + d[1:]
	case m == Philippines && len(d) == 11 && strings.HasPrefix(d, "09"):
		return "63" + d[1:]
	case m == Philippines && len(d) == 10 && d[0] == '9':
		return "63" + d
	}
	return d
}

// WhatsAppURL is a click-to-chat link that opens WhatsApp on the user's own
// phone with text already typed. The tool never sends anything itself: the
// person tapping the link reads the message and presses send.
func WhatsAppURL(phone string, m Market, text string) string {
	q := strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	if d := WhatsAppDigits(phone, m); d != "" {
		return "https://wa.me/" + d + "?text=" + q
	}
	return "https://wa.me/?text=" + q
}

// TrackingURL is the customer's link; UpdateURL is the driver's.
func TrackingURL(s Settings, c Consignment) string { return s.PublicBase + "/t/" + c.PublicToken }
func UpdateURL(s Settings, c Consignment) string   { return s.PublicBase + "/u/" + c.UpdateToken }

// CustomerMessage is the text sent to the consignee with their link.
func CustomerMessage(s Settings, c Consignment) string {
	greet := "Hello"
	if first := strings.Fields(c.Consignee.Name); len(first) > 0 {
		greet += " " + first[0]
	}
	return fmt.Sprintf("%s, your consignment %s from %s to %s is booked with %s. Track it here: %s",
		greet, c.Number, c.Origin, c.Destination, s.BusinessName, TrackingURL(s, c))
}

// ReplyRef is the shortest reference that identifies c in a reply: the
// running number for a numbered series, else the full number.
func ReplyRef(c Consignment) string {
	if c.Serial > 0 {
		return fmt.Sprint(c.Serial)
	}
	return c.Number
}

// DriverMessage is the text sent to the driver: the one-tap link, and the
// reply codes for when the data connection is too weak to open a page.
func DriverMessage(s Settings, c Consignment) string {
	ref := ReplyRef(c)
	var codes []string
	for i, st := range Codes {
		codes = append(codes, fmt.Sprintf("%d %s", i+1, strings.ToLower(st.Label())))
	}
	return fmt.Sprintf("%s: %s to %s (%s). Update status with one tap: %s\n"+
		"Or reply: %s <code> <place>. Codes: %s. Add \"eta 12/12\" or \"240km\" if you know. Example: %s 2 %s",
		c.Number, c.Origin, c.Destination, c.Vehicle, UpdateURL(s, c),
		ref, strings.Join(codes, ", "), ref, c.Destination)
}
