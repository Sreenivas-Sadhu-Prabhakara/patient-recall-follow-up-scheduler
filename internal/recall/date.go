package recall

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone. A recall is due on a day
// at the clinic, not at an instant, and mixing zones is the classic way to be
// one day out.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ISO is the only format read or written, which is what <input type="date"> sends.
const ISO = "2006-01-02"

// NewDate normalises as it builds: NewDate(2026, 13, 1) is 1 January 2027.
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

func (d Date) time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// Zero reports a date that was never set.
func (d Date) Zero() bool { return d == Date{} }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.time().Format(ISO)
}

// Long is the form a patient reads in a message: "Tue 5 Jan 2027".
func (d Date) Long() string { return d.time().Format("Mon 2 Jan 2006") }

func (d Date) Before(o Date) bool { return d.time().Before(o.time()) }
func (d Date) After(o Date) bool  { return d.time().After(o.time()) }

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist, so
// 2027-02-29 is an error rather than quietly becoming 1 March. Empty is the
// zero date.
func ParseDate(raw string) (Date, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Date{}, nil
	}
	t, err := time.ParseInLocation(ISO, raw, time.UTC)
	if err != nil || t.Format(ISO) != raw {
		return Date{}, fmt.Errorf("%q is not a real date in YYYY-MM-DD form", raw)
	}
	return fromTime(t), nil
}

// MustDate is for tests and literals.
func MustDate(raw string) Date {
	d, err := ParseDate(raw)
	if err != nil {
		panic(err)
	}
	return d
}

func (d Date) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

func (d *Date) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a date must be a YYYY-MM-DD string, not %s", string(raw))
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}

// Today is the day on this machine's own clock and zone: the clinic's day.
// It is read at each request, never cached, so a page left open overnight
// does not keep yesterday.
func Today() Date { return fromTime(time.Now()) }

// DaysBetween counts whole days from a to b; negative when b is earlier.
func DaysBetween(a, b Date) int { return int(b.time().Sub(a.time()).Hours() / 24) }

// AddDays moves a date by whole days.
func AddDays(d Date, days int) Date { return NewDate(d.Year, d.Month, d.Day+days) }

// AddMonths moves a date by whole calendar months and clamps to the last day
// of the target month: 31 Jan + 1 month is 28 Feb (29 in a leap year), never
// 3 March. Go's own AddDate overflows into the next month, which would put a
// recall days late.
func AddMonths(d Date, months int) Date {
	first := NewDate(d.Year, d.Month+time.Month(months), 1)
	last := NewDate(first.Year, first.Month+1, 0).Day
	day := d.Day
	if day > last {
		day = last
	}
	return Date{Year: first.Year, Month: first.Month, Day: day}
}

// Interval units for "recall in N ... from a date".
const (
	UnitDays   = "days"
	UnitWeeks  = "weeks"
	UnitMonths = "months"
)

// After returns the date n units after from, refusing a nonsense interval.
func After(from Date, n int, unit string) (Date, error) {
	if from.Zero() {
		return Date{}, fmt.Errorf("give the date to count from")
	}
	if n < 1 {
		return Date{}, fmt.Errorf("the interval must be at least 1, not %d", n)
	}
	switch unit {
	case UnitDays:
		if n > 3660 {
			return Date{}, fmt.Errorf("%d days is more than ten years", n)
		}
		return AddDays(from, n), nil
	case UnitWeeks:
		if n > 520 {
			return Date{}, fmt.Errorf("%d weeks is more than ten years", n)
		}
		return AddDays(from, 7*n), nil
	case UnitMonths:
		if n > 120 {
			return Date{}, fmt.Errorf("%d months is more than ten years", n)
		}
		return AddMonths(from, n), nil
	}
	return Date{}, fmt.Errorf("%q is not days, weeks or months", unit)
}
