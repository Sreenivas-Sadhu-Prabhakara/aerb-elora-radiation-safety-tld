package rad

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Dose is a radiation dose in whole microsieverts (µSv). Doses are typed and
// shown in millisieverts (mSv), the unit a TLD report prints, but are held as
// integers so that adding four quarters can never drift the way binary floats
// do (0.1 + 0.2 is not 0.3 in a float64).
type Dose int64

// MicroPerMilli: 1 mSv = 1000 µSv.
const MicroPerMilli = 1000

// MSv builds a dose from a whole number of millisieverts, for limits and tests.
func MSv(n int64) Dose { return Dose(n * MicroPerMilli) }

// ParseDose reads a dose typed in mSv: "0.10", "1.25", "12", ".5".
//
// It refuses rather than guesses. A comma is never accepted: no TLD dose
// report needs a thousands separator, and "1,5" could mean 1.5 or 15. A sign,
// a unit, or more than three decimals (finer than 1 µSv) is refused too, with
// the text that was typed, so the user corrects the figure instead of the tool
// silently rounding it.
func ParseDose(raw string) (Dose, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("no dose was typed")
	}
	if strings.Contains(s, ",") {
		return 0, fmt.Errorf("%q has a comma: type the dose in mSv with a decimal point, e.g. 1.5 — a comma could mean 1.5 or 15", raw)
	}
	whole, frac, hasPoint := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasPoint && frac == "" {
		return 0, fmt.Errorf("%q ends in a decimal point: type the digits after it, or none", raw)
	}
	if !digits(whole) || (hasPoint && !digits(frac)) {
		return 0, fmt.Errorf("%q is not a dose: type a plain number of millisieverts (mSv), e.g. 0.25", raw)
	}
	if len(frac) > 3 {
		return 0, fmt.Errorf("%q has more than three decimals: this tool records doses to 0.001 mSv (1 µSv); type the figure as printed on the report", raw)
	}
	if len(whole) > 9 {
		return 0, fmt.Errorf("%q is too large to be a dose in mSv", raw)
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f := int64(0)
	if frac != "" {
		f, _ = strconv.ParseInt((frac + "00")[:3], 10, 64)
	}
	return Dose(w*MicroPerMilli + f), nil
}

func digits(s string) bool {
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

// String is the dose in mSv with at least two decimals and at most three:
// 0.10, 1.25, 0.125, 30.00.
func (d Dose) String() string {
	sign := ""
	v := int64(d)
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%s%d.%03d", sign, v/MicroPerMilli, v%MicroPerMilli)
	if strings.HasSuffix(s, "0") {
		s = s[:len(s)-1]
	}
	return s
}

// MarshalJSON writes the dose as an mSv string, never a float, so the
// interface shows exactly what was stored.
func (d Dose) MarshalJSON() ([]byte, error) { return json.Marshal(d.String()) }

// UnmarshalJSON reads the mSv string written by MarshalJSON.
func (d *Dose) UnmarshalJSON(raw []byte) error {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return fmt.Errorf("a dose must be an mSv string such as \"0.25\", not %s", string(raw))
	}
	neg := strings.HasPrefix(s, "-")
	parsed, err := ParseDose(strings.TrimPrefix(s, "-"))
	if err != nil {
		return err
	}
	if neg {
		parsed = -parsed
	}
	*d = parsed
	return nil
}
