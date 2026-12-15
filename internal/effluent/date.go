package effluent

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no time and no zone.
//
// Every date in this tool is a day written on a log sheet — "reading taken on
// 3 December" — and a clock or a zone has no business anywhere near it.
// Comparing two time.Time values parsed in different zones is the classic way
// to be a day out, and in a register where a missing day is itself the
// violation, being a day out is the whole bug.
type Date struct {
	Year  int        `json:"year"`
	Month time.Month `json:"month"`
	Day   int        `json:"day"`
}

// ISO is the only date format read or written: YYYY-MM-DD, which is what an
// <input type="date"> sends and what a spreadsheet sorts correctly.
const ISO = "2006-01-02"

// NewDate normalises as it builds, so NewDate(2026, 13, 1) is January 2027.
// Callers that need the stricter behaviour use ParseDate, which refuses a day
// that does not exist in its month.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date {
	return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()}
}

// Time is the midnight UTC instant of the day, used only as the engine for
// date arithmetic. It never escapes this package as a time.
func (d Date) Time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

// Zero reports whether the date was never set.
func (d Date) Zero() bool { return d.Year == 0 && d.Month == 0 && d.Day == 0 }

// String renders YYYY-MM-DD, or an empty string for a date never set.
func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format(ISO)
}

// Before, After and Equal compare calendar days.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }
func (d Date) After(o Date) bool  { return d.Time().After(o.Time()) }
func (d Date) Equal(o Date) bool  { return d == o }

// AddDays walks the calendar, so it crosses month and year ends correctly.
func (d Date) AddDays(n int) Date { return fromTime(d.Time().AddDate(0, 0, n)) }

// DaysSince counts whole days from o to d; negative when d is the earlier day.
func (d Date) DaysSince(o Date) int {
	return int(d.Time().Sub(o.Time()).Hours() / 24)
}

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist in its
// month, so 2026-02-30 is an error rather than quietly becoming March. An
// empty string parses to the zero date without complaint, because "not
// recorded" is a legitimate answer from a form.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil {
		return Date{}, fmt.Errorf("%q is not a date in YYYY-MM-DD form", raw)
	}
	// time.Parse normalises an impossible day instead of refusing it, so the
	// only reliable check is to format it back and compare.
	if t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date", raw)
	}
	return fromTime(t), nil
}

// MustParseDate is for tests, where a bad literal is a bug rather than input.
func MustParseDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

// MarshalJSON writes the ISO string, and the zero date as "" rather than a
// 0000-00-00 that no date input will accept.
func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON accepts the ISO string, and also the {year,month,day} object a
// data file written by an older build might hold.
func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		parsed, err := ParseDate(s)
		if err != nil {
			return err
		}
		*d = parsed
		return nil
	}
	var shape struct {
		Year  int        `json:"year"`
		Month time.Month `json:"month"`
		Day   int        `json:"day"`
	}
	if err := json.Unmarshal(raw, &shape); err != nil {
		return fmt.Errorf("could not read a date from %s", string(raw))
	}
	if shape.Year == 0 && shape.Month == 0 && shape.Day == 0 {
		*d = Date{}
		return nil
	}
	*d = NewDate(shape.Year, shape.Month, shape.Day)
	return nil
}

// DateOf is the calendar day a recorded instant fell on, read in that
// instant's own offset. The recording clock and the operator's asserted
// reading date are two different fields and this is how the first becomes a
// day that can be compared with the second.
func DateOf(t time.Time) Date { return fromTime(t) }

// Today is the local calendar day on the machine running the tool.
func Today() Date { return fromTime(time.Now()) }

// MonthDays lists every day of a calendar month, which is the span the
// register view defaults to.
func MonthDays(year int, month time.Month) []Date {
	first := NewDate(year, month, 1)
	out := []Date{}
	for d := first; d.Month == first.Month && d.Year == first.Year; d = d.AddDays(1) {
		out = append(out, d)
	}
	return out
}
