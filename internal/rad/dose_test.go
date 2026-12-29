package rad

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseDoseExact(t *testing.T) {
	cases := map[string]Dose{"0": 0, "0.1": 100, "0.10": 100, ".5": 500, "1.25": 1250, "30": 30000, "0.001": 1, "12.345": 12345}
	for in, want := range cases {
		got, err := ParseDose(in)
		if err != nil || got != want {
			t.Errorf("ParseDose(%q) = %d, %v; want %d µSv", in, got, err, want)
		}
	}
}

// Hazard: a dose typed with a comma or a stray character silently becomes a
// different number. Every one of these must be refused, naming what was typed.
func TestParseDoseRefusesAmbiguousInput(t *testing.T) {
	for _, in := range []string{"1,5", "1,000", "0,25", "1.2345", "-1", "+1", "1e3", "1.", "", "1 mSv", "0x10", "1.2.3"} {
		if _, err := ParseDose(in); err == nil {
			t.Errorf("ParseDose(%q) was accepted", in)
		} else if in != "" && !strings.Contains(err.Error(), in) {
			t.Errorf("error for %q does not quote it: %v", in, err)
		}
	}
}

func TestDoseStringAndJSON(t *testing.T) {
	cases := map[Dose]string{0: "0.00", 100: "0.10", 1250: "1.25", 125: "0.125", 30000: "30.00", 1: "0.001"}
	for d, want := range cases {
		if d.String() != want {
			t.Errorf("%d µSv shows as %q, want %q", d, d.String(), want)
		}
		raw, _ := json.Marshal(d)
		var back Dose
		if err := json.Unmarshal(raw, &back); err != nil || back != d {
			t.Errorf("round trip of %d gave %d, %v", d, back, err)
		}
	}
	// Four quarters of 0.1 add up to exactly 0.4, which a float64 does not.
	var sum Dose
	for i := 0; i < 3; i++ {
		sum += 100
	}
	if sum.String() != "0.30" {
		t.Errorf("0.1 x 3 = %s", sum)
	}
	var bad Dose
	if err := json.Unmarshal([]byte(`0.25`), &bad); err == nil {
		t.Error("a bare JSON float was accepted as a dose")
	}
}

func TestDates(t *testing.T) {
	if got := MustDate("2024-02-29").AddMonths(24); got.String() != "2026-02-28" {
		t.Errorf("29 Feb 2024 + 24 months = %s, want the earlier 2026-02-28", got)
	}
	if got := MustDate("2026-01-31").AddMonths(1); got.String() != "2026-02-28" {
		t.Errorf("31 Jan + 1 month = %s", got)
	}
	if _, err := ParseDate("2026-02-30"); err == nil {
		t.Error("30 February accepted")
	}
	if MustDate("2026-12-29").DaysUntil(MustDate("2027-01-01")) != 3 {
		t.Error("DaysUntil across a year end")
	}
	m, _ := ParseMonth("2026-02")
	if m.Last().String() != "2026-02-28" {
		t.Errorf("last day of Feb 2026 = %s", m.Last())
	}
	if AlignedPeriodStart(Month{2026, 5}, 3) != (Month{2026, 4}) {
		t.Error("May is in the April quarter")
	}
	if _, err := ParseMonth("2026-13"); err == nil {
		t.Error("month 13 accepted")
	}
}
