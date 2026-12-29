package rad

import (
	"strings"
	"testing"
	"time"
)

// Review: a calendar year that is still running cannot read "not exceeded".
// On 29 Dec the Oct–Dec badge has not been read; a worker who joined in the
// current period has no dose on record at all.
func TestRunningYearIsNotWithin(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Asha Rao", "T-1", CategoryWorker, "2026-01")
	dose(t, r, w, "2026-01", "0.35")
	dose(t, r, w, "2026-04", "0.42")
	dose(t, r, w, "2026-07", "0")
	c := check(t, r.YearSummary(w, 2026, today()), "Whole body (effective dose), the year")
	if c.Status != StatusIncomplete || !strings.Contains(c.Text, "2026-10 to 2026-12") || !strings.Contains(c.Text, "At least 0.77") {
		t.Errorf("running year: %s %s", c.Status, c.Text)
	}
	joiner := addWorker(t, r, "New Joiner", "T-2", CategoryTrainee, "2026-10")
	s := r.YearSummary(joiner, 2026, today())
	if s.Worst == StatusWithin {
		t.Errorf("a worker with no dose on record reads within: %+v", s.Checks)
	}
	// Once the year has ended and every period is on record, it can be within.
	doseAt(t, r, w, "2026-10", "0.1", later)
	if c := check(t, r.YearSummary(w, 2026, MustDate("2027-01-05")), "Whole body (effective dose), the year"); c.Status != StatusWithin {
		t.Errorf("complete year: %s %s", c.Status, c.Text)
	}
}

// Review: the Oct–Dec report arrives in the new year. An exceedance in the
// year just ended must still be on the board.
func TestBoardShowsLastYearsExceedance(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Joseph D", "T-4", CategoryWorker, "2026-01")
	at := time.Date(2027, 1, 20, 9, 0, 0, 0, time.UTC)
	for _, q := range []string{"2026-01", "2026-04", "2026-07"} {
		dose(t, r, w, q, "8")
	}
	doseAt(t, r, w, "2026-10", "7.001", at)
	found := 0
	for _, it := range itemsFor(r.BuildBoard(DateOf(at), nil), "dose") {
		if it.Level == LevelOverdue && strings.Contains(it.What, "2026") && strings.Contains(it.What, "OVER THE LIMIT: 31.001") {
			found++
		}
	}
	if found != 1 {
		t.Errorf("2026 exceedance shown %d times on the 2027 board", found)
	}
	// A declared pregnancy is not listed twice when both years are checked.
	p := addWorker(t, r, "Priya S", "T-5", CategoryWorker, "2026-01")
	dose(t, r, p, "2026-07", "1.5")
	p.PregnancyDeclared = MustDate("2026-08-10")
	if _, _, err := r.PutWorker(p, false, now); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, it := range itemsFor(r.BuildBoard(DateOf(at), nil), "dose") {
		if strings.Contains(it.What, "Declared pregnancy") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("pregnancy exceedance listed %d times", n)
	}
}

// Review: a 17-year-old entered as a worker by mistake. Once the roster says
// trainee, past years are judged against trainee limits too.
func TestRosterFixToTraineeAppliesToPastYears(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Kiran", "T-17", CategoryWorker, "2026-01")
	fullYear(t, r, w, "2", "2", "2", "1") // 7 mSv: within 30, over a trainee's 6
	w.Category = CategoryTrainee
	if _, _, err := r.PutWorker(w, false, now); err != nil {
		t.Fatal(err)
	}
	s := r.YearSummary(w, 2026, MustDate("2027-02-01"))
	if s.Category != CategoryTrainee || check(t, s, "Whole body (effective dose)").Status != StatusOver {
		t.Errorf("roster fix ignored for a past year: %s %+v", s.Category, s.Checks[0])
	}
}
