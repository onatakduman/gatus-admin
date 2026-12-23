package configio

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the image may come without a time zone database

	"gopkg.in/yaml.v3"
)

// ── Maintenance ───────────────────────────────────────────────────────────

type MaintenanceFileDoc struct {
	Maintenance *Maintenance   `yaml:"maintenance,omitempty"`
	Extra       map[string]any `yaml:",inline"`
}

// Maintenance is the one global window Gatus has. It repeats every day, or on
// the days listed in Every.
type Maintenance struct {
	Enabled  *bool                `yaml:"enabled,omitempty"`
	Start    string               `yaml:"start,omitempty"`
	Duration string               `yaml:"duration,omitempty"`
	Timezone string               `yaml:"timezone,omitempty"`
	Every    StringList           `yaml:"every,omitempty"`
	Extra    map[string]yaml.Node `yaml:",inline"`
}

// WeekDays are the only names Gatus accepts in Every.
var WeekDays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

var hhmm = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Validate reports what would keep Gatus from starting.
func (m *Maintenance) Validate() error {
	if !hhmm.MatchString(m.Start) {
		return errors.New("the start has to be a time of day like 23:00")
	}
	if d, err := time.ParseDuration(m.Duration); err != nil || d <= 0 || d > 24*time.Hour {
		return errors.New("the duration has to be like 1h30m, and at most 24h")
	}
	if _, err := time.LoadLocation(m.Timezone); err != nil {
		return errors.New("unknown time zone; use a name like Europe/Istanbul")
	}
	for _, day := range m.Every {
		if !slices.Contains(WeekDays, day) {
			return fmt.Errorf("unknown day %q", day)
		}
	}
	return nil
}

// LoadMaintenance reads the global window. Earlier versions of this panel saved
// a windows[] list, or an end time in place of the duration, which keep Gatus
// from starting. One window that Gatus can express is converted; dropped
// describes the others. The file only changes when the document is saved.
func LoadMaintenance(path string) (doc *MaintenanceFileDoc, converted bool, dropped []string, err error) {
	doc = &MaintenanceFileDoc{}
	if err := Load(path, doc); err != nil {
		return nil, false, nil, err
	}
	m := doc.Maintenance
	if m == nil {
		m = &Maintenance{}
		doc.Maintenance = m
	}
	if end, ok := m.Extra["end"]; ok {
		delete(m.Extra, "end")
		if m.Duration == "" {
			m.Duration = durationUntil(m.Start, end.Value)
			converted = true
		}
	}
	if len(m.Every) == 1 && m.Every[0] == "daily" {
		m.Every = nil
	}
	if list, ok := m.Extra["windows"]; ok {
		delete(m.Extra, "windows")
		var windows []MWindow
		if err := list.Decode(&windows); err != nil {
			return nil, false, nil, err
		}
		for _, w := range windows {
			if m.Start == "" && m.Duration == "" && w.toGlobal(m) {
				converted = true
			} else {
				dropped = append(dropped, w.describe())
			}
		}
	}
	return doc, converted, dropped, nil
}

// toGlobal copies the window to m if that is exactly what it says. A window for
// one date, for certain endpoints or once a month would silence alerts at other
// times too, so it is left out.
func (w MWindow) toGlobal(m *Maintenance) bool {
	if len(w.Endpoints) > 0 {
		return false
	}
	g := Maintenance{Start: w.Start, Duration: w.Duration}
	if hhmm.MatchString(w.Duration) { // an end time, from the oldest format
		g.Duration = durationUntil(w.Start, w.Duration)
	}
	if t, err := time.Parse(time.RFC3339, w.Start); err == nil {
		t = t.UTC()
		g.Start, g.Timezone = t.Format("15:04"), "UTC"
		switch w.Recurring {
		case "daily":
		case "weekly":
			g.Every = StringList{t.Weekday().String()}
		default:
			return false
		}
	} else if slices.Contains(WeekDays, w.Recurring) {
		g.Every = StringList{w.Recurring}
	} else if w.Recurring != "" && w.Recurring != "daily" {
		return false
	}
	if g.Validate() != nil {
		return false
	}
	m.Start, m.Duration, m.Timezone, m.Every = g.Start, g.Duration, g.Timezone, g.Every
	return true
}

func (w MWindow) describe() string {
	var parts []string
	for _, s := range []string{w.Start, w.Duration, w.Recurring, strings.Join(w.Endpoints, " + ")} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.TrimSpace(w.Name + " (" + strings.Join(parts, ", ") + ")")
}

func durationUntil(start, end string) string {
	from, err1 := time.Parse("15:04", start)
	to, err2 := time.Parse("15:04", end)
	if err1 != nil || err2 != nil || from.Equal(to) {
		return ""
	}
	d := to.Sub(from)
	if d < 0 {
		d += 24 * time.Hour
	}
	s := strings.TrimSuffix(d.String(), "0s") // 2h0m0s → 2h
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
