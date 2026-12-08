package track

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Series rules for the running LR number.
const (
	SeriesFinancialYear = "fy"   // restart every 1 April (India's financial year)
	SeriesCalendarYear  = "year" // restart every 1 January
	SeriesNone          = "none" // one number line forever
)

// Defaults. Every one of them is the owner's to change in Settings.
const (
	// DefaultKmPerDay is the distance a loaded truck is assumed to cover in a
	// day when working out an arrival date from kilometres. It is this
	// tool's planning figure, not a regulatory one: set your own fleet's.
	DefaultKmPerDay = 300
	// DefaultStaleHours is how long a moving consignment may go without an
	// update before the board flags it.
	DefaultStaleHours = 24
	DefaultPrefix     = "LR"
	DefaultAccent     = "#0e7490"
)

// Settings is the transporter's own branding and planning figures.
type Settings struct {
	BusinessName string `json:"businessName"`
	Tagline      string `json:"tagline"`
	// Phone and WhatsApp are shown on the public tracking page so the
	// customer can reach the office instead of the driver.
	Phone    string `json:"phone"`
	WhatsApp string `json:"whatsApp"`
	Accent   string `json:"accent"`
	Market   Market `json:"market"`

	Prefix string `json:"prefix"`
	Series string `json:"series"`

	// PublicBase is the address customers reach this tool on, e.g.
	// https://track.example.in. Tracking links are built on it.
	PublicBase string `json:"publicBase"`

	KmPerDay   int `json:"kmPerDay"`
	StaleHours int `json:"staleHours"`
}

// DefaultSettings is an Indian transporter with the defaults above.
func DefaultSettings() Settings {
	return Settings{
		BusinessName: "Your Transport Co.",
		Accent:       DefaultAccent,
		Market:       India,
		Prefix:       DefaultPrefix,
		Series:       SeriesFinancialYear,
		KmPerDay:     DefaultKmPerDay,
		StaleHours:   DefaultStaleHours,
	}
}

var (
	accentPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	prefixPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,12}$`)
)

// Normalise fills in anything missing with the defaults, so an old or
// hand-edited data file still loads.
func (s *Settings) Normalise() {
	d := DefaultSettings()
	if s.Market == "" {
		s.Market = d.Market
	}
	if s.Prefix == "" {
		s.Prefix = d.Prefix
	}
	if s.Series == "" {
		if s.Market == Philippines {
			s.Series = SeriesCalendarYear
		} else {
			s.Series = d.Series
		}
	}
	if s.Accent == "" {
		s.Accent = d.Accent
	}
	if s.KmPerDay <= 0 {
		s.KmPerDay = d.KmPerDay
	}
	if s.StaleHours <= 0 {
		s.StaleHours = d.StaleHours
	}
	s.PublicBase = strings.TrimRight(strings.TrimSpace(s.PublicBase), "/")
}

// Validate refuses settings that would break a link, a number or a page.
func (s Settings) Validate() error {
	if strings.TrimSpace(s.BusinessName) == "" {
		return fmt.Errorf("the business name is shown on every tracking page and cannot be empty")
	}
	if len(s.BusinessName) > 80 || len(s.Tagline) > 120 {
		return fmt.Errorf("keep the business name under 80 characters and the tagline under 120")
	}
	if _, err := ParseMarket(string(s.Market)); err != nil {
		return err
	}
	if !accentPattern.MatchString(s.Accent) {
		return fmt.Errorf("the brand colour %q must be written #rrggbb", s.Accent)
	}
	if !prefixPattern.MatchString(s.Prefix) {
		return fmt.Errorf("the LR prefix %q must be 1 to 12 letters, digits or hyphens", s.Prefix)
	}
	switch s.Series {
	case SeriesFinancialYear, SeriesCalendarYear, SeriesNone:
	default:
		return fmt.Errorf("the numbering series %q must be fy, year or none", s.Series)
	}
	if s.KmPerDay < 1 || s.KmPerDay > 2000 {
		return fmt.Errorf("kilometres a day must be between 1 and 2000, not %d", s.KmPerDay)
	}
	if s.StaleHours < 1 || s.StaleHours > 720 {
		return fmt.Errorf("the no-update alert must be between 1 and 720 hours, not %d", s.StaleHours)
	}
	if s.PublicBase != "" {
		u, err := url.Parse(s.PublicBase)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("the public address %q must look like https://track.example.com", s.PublicBase)
		}
	}
	return nil
}

// InkOn picks black or white text for a button filled with the brand colour,
// whichever has the higher WCAG contrast against it, so an owner who picks a
// pale yellow still gets readable buttons.
func InkOn(hex string) string {
	if !accentPattern.MatchString(hex) {
		return "#ffffff"
	}
	var lum float64
	for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
		v, _ := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		c := float64(v) / 255
		if c <= 0.03928 {
			c /= 12.92
		} else {
			c = math.Pow((c+0.055)/1.055, 2.4)
		}
		lum += weight * c
	}
	// Contrast with white is 1.05/(L+0.05); with black (L+0.05)/0.05.
	if 1.05/(lum+0.05) >= (lum+0.05)/0.05 {
		return "#ffffff"
	}
	return "#111111"
}
