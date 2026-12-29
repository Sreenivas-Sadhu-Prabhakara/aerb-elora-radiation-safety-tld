package rad

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Date is a calendar day with no clock and no zone: the day printed on a
// licence, a QA report or a dose report.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ISO is the only format read or written.
const ISO = "2006-01-02"

// NewDate builds a date, normalising overflow (13th month becomes January).
func NewDate(year int, month time.Month, day int) Date {
	return fromTime(time.Date(year, month, day, 0, 0, 0, 0, time.UTC))
}

func fromTime(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

// DateOf is the calendar day of an instant in the machine's own zone.
func DateOf(t time.Time) Date { return Date{Year: t.Year(), Month: t.Month(), Day: t.Day()} }

// Time is midnight UTC of the day, used only for arithmetic.
func (d Date) Time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// Zero reports a date that was never set: "not recorded".
func (d Date) Zero() bool { return d == Date{} }

func (d Date) String() string {
	if d.Zero() {
		return ""
	}
	return d.Time().Format(ISO)
}

// Before and After compare calendar days.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }
func (d Date) After(o Date) bool  { return d.Time().After(o.Time()) }

// DaysUntil is the number of whole days from d to o (negative if o is earlier).
func (d Date) DaysUntil(o Date) int { return int(o.Time().Sub(d.Time()).Hours() / 24) }

// AddMonths adds whole calendar months. A day that does not exist in the
// target month is clamped to that month's last day, never rolled into the
// next month: 29 Feb 2024 + 24 months is 28 Feb 2026, the earlier and so the
// safer reading of a due date.
func (d Date) AddMonths(n int) Date {
	first := time.Date(d.Year, d.Month, 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	last := first.AddDate(0, 1, -1).Day()
	day := d.Day
	if day > last {
		day = last
	}
	return Date{Year: first.Year(), Month: first.Month(), Day: day}
}

// MonthOf is the calendar month the day falls in.
func (d Date) MonthOf() Month { return Month{Year: d.Year, Month: d.Month} }

// ParseDate reads YYYY-MM-DD and refuses a day that does not exist. An empty
// string is the zero date ("not recorded").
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

// Month is a calendar month, the unit TLD monitoring periods are built from.
type Month struct {
	Year  int
	Month time.Month
}

// Index counts months from year 0 so months can be compared and stepped.
func (m Month) Index() int { return m.Year*12 + int(m.Month) - 1 }

// MonthFromIndex is the inverse of Index.
func MonthFromIndex(i int) Month { return Month{Year: i / 12, Month: time.Month(i%12 + 1)} }

// Add steps whole months.
func (m Month) Add(n int) Month { return MonthFromIndex(m.Index() + n) }

// Zero reports a month that was never set.
func (m Month) Zero() bool { return m == Month{} }

// First is the first day of the month.
func (m Month) First() Date { return Date{Year: m.Year, Month: m.Month, Day: 1} }

// Last is the last day of the month.
func (m Month) Last() Date { return m.Add(1).First().prevDay() }

func (d Date) prevDay() Date { return fromTime(d.Time().AddDate(0, 0, -1)) }

func (m Month) String() string {
	if m.Zero() {
		return ""
	}
	return fmt.Sprintf("%04d-%02d", m.Year, int(m.Month))
}

// ParseMonth reads YYYY-MM. Empty is the zero month.
func ParseMonth(raw string) (Month, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Month{}, nil
	}
	t, err := time.ParseInLocation("2006-01", raw, time.UTC)
	if err != nil || t.Format("2006-01") != raw {
		return Month{}, fmt.Errorf("%q is not a month in YYYY-MM form", raw)
	}
	return Month{Year: t.Year(), Month: t.Month()}, nil
}

func (m Month) MarshalJSON() ([]byte, error) { return json.Marshal(m.String()) }

func (m *Month) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a month must be a YYYY-MM string, not %s", string(raw))
	}
	parsed, err := ParseMonth(s)
	if err != nil {
		return err
	}
	*m = parsed
	return nil
}
