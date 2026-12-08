package track

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A driver's WhatsApp reply is short and typed with a thumb at a fuel stop:
//
//	42 2 Nashik
//	LR/2026-27/0042 transit Nashik 240km
//	42 hub Bhiwandi eta 12/12
//	42 held Kasara ghat - landslide, road shut
//	42 delivered Ramesh
//
// The first word is the LR number (or just its running number), the next is
// a status word or its one-digit code, and the rest is the place or a note.
// "eta <date>" and "<n> km" can go anywhere after the status.

// Codes are the one-digit replies offered in the message sent to the driver.
var Codes = []Status{PickedUp, InTransit, AtHub, OutForDelivery, Delivered, Held, Returned}

var statusWords = map[string]Status{
	"picked": PickedUp, "pickup": PickedUp, "picked up": PickedUp, "loaded": PickedUp, "pick": PickedUp,
	"transit": InTransit, "in transit": InTransit, "moving": InTransit, "on way": InTransit, "running": InTransit, "chalu": InTransit,
	"hub": AtHub, "at hub": AtHub, "reached": AtHub, "reached hub": AtHub, "godown": AtHub, "bodega": AtHub,
	"ofd": OutForDelivery, "out": OutForDelivery, "out for delivery": OutForDelivery, "delivering": OutForDelivery,
	"delivered": Delivered, "del": Delivered, "dlv": Delivered, "done": Delivered, "pod": Delivered,
	"held": Held, "hold": Held, "delay": Held, "delayed": Held, "stuck": Held, "breakdown": Held,
	"returned": Returned, "return": Returned, "rto": Returned,
}

// Reply is one parsed reply line.
type Reply struct {
	Ref         string    `json:"ref"`
	Status      Status    `json:"status"`
	Place       string    `json:"place"`
	Note        string    `json:"note"`
	ETA         string    `json:"eta"`
	RemainingKm int       `json:"remainingKm"`
	At          time.Time `json:"at"`
	From        string    `json:"from"`
}

// ErrNotAnUpdate marks a line that is not trying to be an update at all —
// chat, a greeting, WhatsApp's own "messages are end-to-end encrypted" line —
// so a pasted chat export skips it quietly instead of reporting an error.
var ErrNotAnUpdate = errors.New("not an update")

var (
	// [14:32, 12/08/2026] Ravi: text   — a message copied from the app
	copiedPrefix = regexp.MustCompile(`^\[(\d{1,2}):(\d{2})(?:\s*([ap])\.?\s?m\.?)?,\s*(\d{1,2})/(\d{1,2})/(\d{2,4})\]\s*([^:]{1,60}):\s*(.*)$`)
	// 12/08/2026, 14:32 - Ravi: text   — a line of an exported chat
	exportPrefix = regexp.MustCompile(`^(\d{1,2})/(\d{1,2})/(\d{2,4}),?\s+(\d{1,2}):(\d{2})(?:\s*([ap])\.?\s?m\.?)?\s+-\s+([^:]{1,60}):\s*(.*)$`)
	kmToken      = regexp.MustCompile(`^(\d{1,5})\s?km$`)
	refToken     = regexp.MustCompile(`^#?[A-Za-z0-9][A-Za-z0-9/-]{0,39}$`)
)

// ParseReply reads one line. m decides how a short date is read; now is
// used for "today", "tomorrow" and a date written without a year.
func ParseReply(line string, m Market, now time.Time) (Reply, error) {
	line = normaliseSpaces(line)
	var r Reply
	if g := copiedPrefix.FindStringSubmatch(line); g != nil {
		at, err := chatTime(m, g[4], g[5], g[6], g[1], g[2], g[3])
		if err != nil {
			return Reply{}, err
		}
		r.At, r.From, line = at, strings.TrimSpace(g[7]), g[8]
	} else if g := exportPrefix.FindStringSubmatch(line); g != nil {
		at, err := chatTime(m, g[1], g[2], g[3], g[4], g[5], g[6])
		if err != nil {
			return Reply{}, err
		}
		r.At, r.From, line = at, strings.TrimSpace(g[7]), g[8]
	}

	words := strings.Fields(line)
	// "LR 42 transit" — the document's name written as its own word.
	if len(words) >= 3 && isDigits(words[1]) {
		switch strings.ToUpper(words[0]) {
		case "LR", "CN", "GR", "DR":
			words = words[1:]
		}
	}
	if len(words) < 2 || !refToken.MatchString(words[0]) || !strings.ContainsAny(words[0], "0123456789") {
		return Reply{}, ErrNotAnUpdate
	}
	r.Ref = strings.TrimPrefix(words[0], "#")
	rest := words[1:]

	status, used := matchStatus(rest)
	if used == 0 {
		return Reply{}, fmt.Errorf("%q is not a status — reply with a code 1 to %d or a word like transit, hub, delivered", rest[0], len(Codes))
	}
	r.Status = status
	rest = rest[used:]

	var free []string
	for i := 0; i < len(rest); i++ {
		w := strings.ToLower(rest[i])
		switch {
		case w == "eta" && i+1 < len(rest):
			eta, err := parseLooseDate(rest[i+1], m, now)
			if err != nil {
				return Reply{}, err
			}
			r.ETA = eta
			i++
		case w == "km" && i+1 < len(rest) && isDigits(rest[i+1]):
			r.RemainingKm, _ = strconv.Atoi(rest[i+1])
			i++
		case kmToken.MatchString(w):
			r.RemainingKm, _ = strconv.Atoi(kmToken.FindStringSubmatch(w)[1])
		case i+1 < len(rest) && isDigits(w) && strings.ToLower(rest[i+1]) == "km":
			r.RemainingKm, _ = strconv.Atoi(w)
			i++
		default:
			free = append(free, rest[i])
		}
	}
	text := strings.Join(free, " ")

	// "Kasara ghat - landslide" splits into a place and a note.
	place, note, split := cutAny(text, " - ", ";", " | ")
	switch r.Status {
	case Delivered:
		if text != "" {
			r.Note = "Received by " + text
		}
	case Held, Returned:
		if split {
			r.Place, r.Note = place, note
		} else {
			r.Note = text
		}
	default:
		r.Place, r.Note = place, note
	}
	return r, nil
}

func normaliseSpaces(s string) string {
	s = strings.NewReplacer(" ", " ", " ", " ", "‎", "", "‏", "").Replace(s)
	return strings.TrimSpace(s)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func cutAny(s string, seps ...string) (before, after string, found bool) {
	for _, sep := range seps {
		if b, a, ok := strings.Cut(s, sep); ok {
			return strings.TrimSpace(b), strings.TrimSpace(a), true
		}
	}
	return strings.TrimSpace(s), "", false
}

// matchStatus reads the status from the start of words, trying the longest
// phrase first ("out for delivery" before "out").
func matchStatus(words []string) (Status, int) {
	if len(words) == 0 {
		return "", 0
	}
	if n, err := strconv.Atoi(words[0]); err == nil && n >= 1 && n <= len(Codes) && len(words[0]) == 1 {
		return Codes[n-1], 1
	}
	for size := 3; size >= 1; size-- {
		if size > len(words) {
			continue
		}
		phrase := strings.ToLower(strings.Trim(strings.Join(words[:size], " "), ".,!:"))
		if s, ok := statusWords[phrase]; ok {
			return s, size
		}
	}
	return "", 0
}

// chatTime reads a WhatsApp timestamp. The date order follows the phone's
// region, which for these two markets is the market's own.
func chatTime(m Market, a, b, year, hour, minute, ampm string) (time.Time, error) {
	day, month := a, b
	if !m.DayFirst() {
		day, month = b, a
	}
	d, _ := strconv.Atoi(day)
	mo, _ := strconv.Atoi(month)
	y, _ := strconv.Atoi(year)
	if y < 100 {
		y += 2000
	}
	h, _ := strconv.Atoi(hour)
	mi, _ := strconv.Atoi(minute)
	switch strings.ToLower(ampm) {
	case "p":
		if h < 12 {
			h += 12
		}
	case "a":
		if h == 12 {
			h = 0
		}
	}
	t := time.Date(y, time.Month(mo), d, h, mi, 0, 0, m.Zone())
	if t.Day() != d || int(t.Month()) != mo || h > 23 || mi > 59 {
		return time.Time{}, fmt.Errorf("the message time %s/%s/%s %s:%s is not a real date", a, b, year, hour, minute)
	}
	return t, nil
}

// parseLooseDate reads the ways a driver writes a date: today, tomorrow,
// +2, 2026-12-12, 12/12, 12-12-2026. A date with no year is the next one on
// or after today, so "eta 3/1" sent on 30 December means 3 January.
func parseLooseDate(raw string, m Market, now time.Time) (string, error) {
	w := strings.ToLower(strings.Trim(raw, ".,"))
	today := DateOf(now, m)
	switch w {
	case "today", "aaj", "ngayon":
		return today, nil
	case "tomorrow", "tmrw", "tmr", "kal", "bukas":
		return AddDays(today, 1), nil
	}
	if strings.HasPrefix(w, "+") {
		n, err := strconv.Atoi(w[1:])
		if err != nil || n < 0 || n > 60 {
			return "", fmt.Errorf("%q is not a number of days", raw)
		}
		return AddDays(today, n), nil
	}
	if d, err := ParseDate(w); err == nil && d != "" {
		return d, nil
	}
	parts := strings.FieldsFunc(w, func(r rune) bool { return r == '/' || r == '-' || r == '.' })
	if len(parts) != 2 && len(parts) != 3 {
		return "", fmt.Errorf("%q is not a date — write it like 12/12, +2 or tomorrow", raw)
	}
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", fmt.Errorf("%q is not a date — write it like 12/12, +2 or tomorrow", raw)
		}
		nums[i] = n
	}
	day, month := nums[0], nums[1]
	if !m.DayFirst() {
		day, month = nums[1], nums[0]
	}
	local := now.In(m.Zone())
	year := local.Year()
	if len(nums) == 3 {
		year = nums[2]
		if year < 100 {
			year += 2000
		}
	}
	t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if t.Day() != day || int(t.Month()) != month {
		return "", fmt.Errorf("%q is not a real date", raw)
	}
	out := t.Format(dateLayout)
	if len(nums) == 2 && out < today {
		out = t.AddDate(1, 0, 0).Format(dateLayout)
	}
	return out, nil
}

// ReplyResult reports what happened to one pasted line.
type ReplyResult struct {
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Outcome string `json:"outcome"` // applied, skipped or error
	Number  string `json:"number,omitempty"`
	Status  Status `json:"status,omitempty"`
	Message string `json:"message"`
}

// ApplyReplies applies every reply line in text, in order. A line that fails
// is reported and the rest carry on; a line that is plainly chat is skipped.
// The same line pasted twice is applied once, because a second identical
// update at the same minute is a re-paste, not news.
func (b *Book) ApplyReplies(text string, now time.Time) []ReplyResult {
	results := []ReplyResult{}
	for i, raw := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		res := ReplyResult{Line: i + 1, Text: line}
		r, err := ParseReply(line, b.Settings.Market, now)
		switch {
		case errors.Is(err, ErrNotAnUpdate):
			res.Outcome, res.Message = "skipped", "not an update"
			results = append(results, res)
			continue
		case err != nil:
			res.Outcome, res.Message = "error", err.Error()
			results = append(results, res)
			continue
		}
		c, err := b.Resolve(r.Ref)
		if err != nil {
			res.Outcome, res.Message = "error", err.Error()
			results = append(results, res)
			continue
		}
		res.Number, res.Status = c.Number, r.Status
		if duplicate(c, r) {
			res.Outcome, res.Message = "skipped", "already recorded"
			results = append(results, res)
			continue
		}
		if _, err := b.Apply(c.Number, Update{
			Status: r.Status, Place: r.Place, Note: r.Note, ETA: r.ETA,
			RemainingKm: r.RemainingKm, At: r.At, Source: "whatsapp", By: r.From,
		}, now); err != nil {
			res.Outcome, res.Message = "error", err.Error()
		} else {
			res.Outcome, res.Message = "applied", r.Status.Label()
		}
		results = append(results, res)
	}
	return results
}

func duplicate(c Consignment, r Reply) bool {
	for _, e := range c.Events {
		if e.Status == r.Status && e.Place == r.Place && e.Note == r.Note && !r.At.IsZero() && e.At.Equal(r.At) {
			return true
		}
	}
	return false
}
