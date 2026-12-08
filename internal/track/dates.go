package track

import (
	"fmt"
	"strings"
	"time"
)

// Civil dates (a delivery date, a promised-by date) are kept as YYYY-MM-DD
// strings: they sort correctly as text, they read the same in the JSON file
// as on screen, and they carry no time zone to go wrong.
const dateLayout = "2006-01-02"

// ParseDate checks a YYYY-MM-DD date and returns it in canonical form. An
// empty string is allowed and means "not set".
func ParseDate(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	t, err := time.Parse(dateLayout, raw)
	if err != nil {
		return "", fmt.Errorf("%q is not a date in the form YYYY-MM-DD", raw)
	}
	return t.Format(dateLayout), nil
}

// DateOf is the civil date of instant t on the market's clock.
func DateOf(t time.Time, m Market) string { return t.In(m.Zone()).Format(dateLayout) }

// AddDays moves a YYYY-MM-DD date by n calendar days.
func AddDays(date string, n int) string {
	t, err := time.Parse(dateLayout, date)
	if err != nil {
		return date
	}
	return t.AddDate(0, 0, n).Format(dateLayout)
}

// DaysBetween is the number of calendar days from a to b (negative if b is
// earlier). Both must be YYYY-MM-DD.
func DaysBetween(a, b string) int {
	ta, errA := time.Parse(dateLayout, a)
	tb, errB := time.Parse(dateLayout, b)
	if errA != nil || errB != nil {
		return 0
	}
	return int(tb.Sub(ta).Hours() / 24)
}

// ceilDiv divides two positive integers rounding up.
func ceilDiv(a, b int) int {
	if b <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// FinancialYear is the Indian financial year (April to March) an instant
// falls in, written 2026-27.
func FinancialYear(t time.Time, m Market) string {
	local := t.In(m.Zone())
	start := local.Year()
	if local.Month() < time.April {
		start--
	}
	return fmt.Sprintf("%d-%02d", start, (start+1)%100)
}
