package rad

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func today() Date { return DateOf(now) }

func mustMonth(s string) Month {
	m, err := ParseMonth(s)
	if err != nil {
		panic(err)
	}
	return m
}

func dp(s string) *Dose {
	d, err := ParseDose(s)
	if err != nil {
		panic(err)
	}
	return &d
}

func addWorker(t *testing.T, r *Register, name, badge, cat, start string) Worker {
	t.Helper()
	w, _, err := r.PutWorker(Worker{Name: name, BadgeNo: badge, Category: cat, StartMonth: mustMonth(start)}, false, now)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func dose(t *testing.T, r *Register, w Worker, period, wb string) BadgeEntry {
	t.Helper()
	return doseAt(t, r, w, period, wb, now)
}

var later = time.Date(2027, 1, 5, 9, 0, 0, 0, time.UTC)

func doseAt(t *testing.T, r *Register, w Worker, period, wb string, at time.Time) BadgeEntry {
	t.Helper()
	e, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth(period), Result: ResultReported, WholeBody: *dp(wb), Skin: dp(wb), Lens: dp("0"), Extremity: dp("0")}, at)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func check(t *testing.T, s Summary, prefix string) Check {
	t.Helper()
	for _, c := range s.Checks {
		if strings.HasPrefix(c.Name, prefix) {
			return c
		}
	}
	t.Fatalf("no check %q in %+v", prefix, s.Checks)
	return Check{}
}

// fullYear records four quarters for 2026, so the year is complete.
func fullYear(t *testing.T, r *Register, w Worker, q1, q2, q3, q4 string) {
	t.Helper()
	dose(t, r, w, "2026-01", q1)
	dose(t, r, w, "2026-04", q2)
	dose(t, r, w, "2026-07", q3)
	doseAt(t, r, w, "2026-10", q4, later)
}

// Hazard 1: a quarter with no dose record must not read as nought. The year
// is "incomplete", never "within the limit".
func TestMissingQuarterIsIncompleteNotWithin(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Asha Rao", "T-1", CategoryWorker, "2026-01")
	dose(t, r, w, "2026-01", "0.20")
	dose(t, r, w, "2026-07", "0.30")
	// 2026-10 quarter ends in December; on 29 Dec it is not yet expected.
	s := r.YearSummary(w, 2026, today())
	c := check(t, s, "Whole body (effective dose), the year")
	if c.Status != StatusIncomplete {
		t.Fatalf("status %s, want incomplete: %s", c.Status, c.Text)
	}
	if !strings.Contains(c.Text, "2026-04 to 2026-06") || !strings.Contains(c.Text, "At least 0.50") {
		t.Errorf("text does not name the gap or the floor: %s", c.Text)
	}
	if s.Worst == StatusWithin {
		t.Error("summary reads as within with a quarter missing")
	}
}

func TestLostBadgeIsIncompleteAndBDLIsZero(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Asha Rao", "T-1", CategoryWorker, "2026-01")
	dose(t, r, w, "2026-01", "0.20")
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-04"), Result: ResultLost}, now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-07"), Result: ResultBDL, WholeBody: MSv(5)}, now); err != nil {
		t.Fatal(err)
	}
	s := r.YearSummary(w, 2026, today())
	c := check(t, s, "Whole body (effective dose), the year")
	if c.Status != StatusIncomplete || !strings.Contains(c.Text, "lost or not read for 2026-04 to 2026-06") {
		t.Fatalf("lost badge not reported: %s %s", c.Status, c.Text)
	}
	if c.Total != 200 {
		t.Errorf("BDL must count as 0 (any typed value is dropped); total %s", c.Total)
	}
}

// Hazard 2: the right limit, at the boundary.
func TestYearLimitBoundary(t *testing.T) {
	r := New()
	w := addWorker(t, r, "A", "1", CategoryWorker, "2026-01")
	fullYear(t, r, w, "10", "10", "10", "0") // exactly 30 mSv
	at := MustDate("2027-01-05")
	c := check(t, r.YearSummary(w, 2026, at), "Whole body (effective dose), the year")
	if c.Status != StatusWithin {
		t.Errorf("exactly 30 mSv: %s (%s)", c.Status, c.Text)
	}
	r2 := New()
	w2 := addWorker(t, r2, "B", "2", CategoryWorker, "2026-01")
	fullYear(t, r2, w2, "10", "10", "10", "0.001")
	c2 := check(t, r2.YearSummary(w2, 2026, at), "Whole body (effective dose), the year")
	if c2.Status != StatusOver || c2.Total.String() != "30.001" {
		t.Errorf("30.001 mSv: %s %s", c2.Status, c2.Total)
	}
}

func TestTraineeGetsTraineeLimits(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Trainee", "9", CategoryTrainee, "2026-01")
	fullYear(t, r, w, "2", "2", "2", "0.5") // 6.5 mSv: within a worker's 30, over a trainee's 6
	s := r.YearSummary(w, 2026, MustDate("2027-01-05"))
	c := check(t, s, "Whole body (effective dose), the year — apprentice")
	if c.Status != StatusOver || c.Limit != MSv(6) {
		t.Errorf("trainee: %s against %s", c.Status, c.Limit)
	}
	for _, ck := range s.Checks {
		if strings.HasPrefix(ck.Name, "Skin") && ck.Limit != MSv(150) {
			t.Errorf("trainee skin limit %s", ck.Limit)
		}
		if strings.HasPrefix(ck.Name, "Whole body, five") {
			t.Error("five-year average applied to a trainee")
		}
	}
}

// Changing a trainee to a worker afterwards must not relax the year the
// trainee doses were recorded in.
func TestCategoryChangeDoesNotRelaxPastYear(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Trainee", "9", CategoryTrainee, "2026-01")
	fullYear(t, r, w, "2", "2", "2", "0.5")
	w.Category = CategoryWorker
	_, notes, err := r.PutWorker(w, false, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "4 dose record(s)") {
		t.Errorf("no note naming the records kept at the old category: %v", notes)
	}
	s := r.YearSummary(w, 2026, MustDate("2027-01-05"))
	if s.Category != CategoryTrainee || check(t, s, "Whole body (effective dose)").Status != StatusOver {
		t.Errorf("category change relaxed the year: %s", s.Category)
	}
}

// AERB: 20 mSv a year averaged over five consecutive years on a sliding scale.
// 25 mSv a year for five years is within the 30 mSv single-year limit every
// year and over the 100 mSv five-year total.
func TestFiveYearSlidingTotal(t *testing.T) {
	r := New()
	r.Settings.BadgeMonths = 12
	w := addWorker(t, r, "A", "1", CategoryWorker, "2022-01")
	for _, y := range []string{"2022-01", "2023-01", "2024-01", "2025-01"} {
		dose(t, r, w, y, "25")
	}
	at := MustDate("2027-01-02")
	doseAt(t, r, w, "2026-01", "0.001", later)
	s := r.YearSummary(w, 2026, at)
	if c := check(t, s, "Whole body (effective dose), the year"); c.Status != StatusWithin {
		t.Errorf("year: %s", c.Text)
	}
	if c := check(t, s, "Whole body, five consecutive years 2022–2026"); c.Status != StatusOver || c.Total.String() != "100.001" {
		t.Errorf("five-year: %s %s", c.Status, c.Total)
	}
	// Slide one year on: 2023-2027 drops 2022.
	s2 := r.YearSummary(w, 2027, MustDate("2028-01-02"))
	if c := check(t, s2, "Whole body, five consecutive years 2023–2027"); c.Total.String() != "75.001" {
		t.Errorf("sliding window total %s", c.Total)
	}
}

func TestFiveYearIncompleteBeforeMonitoringStarted(t *testing.T) {
	r := New()
	w := addWorker(t, r, "New joiner", "1", CategoryWorker, "2026-01")
	fullYear(t, r, w, "0.1", "0.1", "0.1", "0.1")
	c := check(t, r.YearSummary(w, 2026, MustDate("2027-01-05")), "Whole body, five")
	if c.Status != StatusIncomplete || !strings.Contains(c.Text, "before monitoring started here") {
		t.Errorf("five-year total with no earlier history read as %s: %s", c.Status, c.Text)
	}
}

// A declared pregnancy: 1 mSv for the rest of it. The quarter in which it was
// declared is counted whole, which can only overstate.
func TestPregnancyCountsWholeDeclarationPeriod(t *testing.T) {
	r := New()
	w := addWorker(t, r, "P", "1", CategoryWorker, "2026-01")
	dose(t, r, w, "2026-01", "5")
	dose(t, r, w, "2026-04", "0.6") // declared mid-quarter on 15 May
	dose(t, r, w, "2026-07", "0.5")
	w.PregnancyDeclared = MustDate("2026-05-15")
	w.PregnancyEnded = MustDate("2026-09-30")
	if _, _, err := r.PutWorker(w, false, now); err != nil {
		t.Fatal(err)
	}
	s := r.YearSummary(w, 2026, today())
	if s.Pregnancy == nil || s.Pregnancy.Total.String() != "1.10" || s.Pregnancy.Status != StatusOver {
		t.Fatalf("pregnancy: %+v", s.Pregnancy)
	}
	if strings.Contains(s.Pregnancy.Text, "5.") {
		t.Error("the quarter before the declaration was counted")
	}
}

func TestPregnancyOngoingIsIncomplete(t *testing.T) {
	r := New()
	w := addWorker(t, r, "P", "1", CategoryWorker, "2026-01")
	dose(t, r, w, "2026-07", "0.1")
	w.PregnancyDeclared = MustDate("2026-08-01")
	r.PutWorker(w, false, now)
	s := r.YearSummary(w, 2026, today())
	if s.Pregnancy.Status != StatusIncomplete || !strings.Contains(s.Pregnancy.Text, "current period has not been read") {
		t.Errorf("ongoing pregnancy read as %s: %s", s.Pregnancy.Status, s.Pregnancy.Text)
	}
}

// Trap 16: a correction recorded late gives the same totals as in order.
func TestReplayOrderDoesNotMatter(t *testing.T) {
	inOrder := New()
	a := addWorker(t, inOrder, "A", "1", CategoryWorker, "2026-01")
	q1 := dose(t, inOrder, a, "2026-01", "9")
	if _, err := inOrder.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: a.ID, Supersedes: q1.ID, Reason: "typo", Result: ResultReported, WholeBody: *dp("0.9")}, now); err != nil {
		t.Fatal(err)
	}
	dose(t, inOrder, a, "2026-04", "1")
	dose(t, inOrder, a, "2026-07", "1")

	late := New()
	b := addWorker(t, late, "A", "1", CategoryWorker, "2026-01")
	q1b := dose(t, late, b, "2026-01", "9")
	dose(t, late, b, "2026-04", "1")
	dose(t, late, b, "2026-07", "1")
	if _, err := late.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: b.ID, Supersedes: q1b.ID, Reason: "typo", Result: ResultReported, WholeBody: *dp("0.9")}, now); err != nil {
		t.Fatal(err)
	}
	x := check(t, inOrder.YearSummary(a, 2026, today()), "Whole body (effective dose)")
	y := check(t, late.YearSummary(b, 2026, today()), "Whole body (effective dose)")
	if x.Total != y.Total || x.Total.String() != "2.90" {
		t.Errorf("in order %s, late %s", x.Total, y.Total)
	}
}

func TestLogRefusesDoublesAndBadCorrections(t *testing.T) {
	r := New()
	w := addWorker(t, r, "A", "1", CategoryWorker, "2026-01")
	e := dose(t, r, w, "2026-01", "1")
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-01"), Result: ResultReported}, now); err == nil {
		t.Error("a second dose for the same quarter was accepted")
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, Supersedes: e.ID, Result: ResultReported}, now); err == nil {
		t.Error("a correction without a reason was accepted")
	}
	c, err := r.AppendBadge(BadgeEntry{Kind: BadgeVoid, Supersedes: e.ID, Reason: "wrong worker"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, Supersedes: e.ID, Reason: "again", Result: ResultBDL}, now); err == nil {
		t.Error("correcting an already-corrected entry was accepted")
	}
	if r.SupersededBy(e.ID) != c.ID || len(r.Badges) != 2 {
		t.Error("the void did not leave the original in the log")
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-02"), Result: ResultBDL}, now); err == nil {
		t.Error("a period not starting on a quarter was accepted")
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-10"), Result: ResultBDL}, now); err == nil {
		t.Error("a dose for a period that has not ended was accepted")
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeIssued, WorkerID: w.ID, PeriodStart: mustMonth("2027-01"), Date: MustDate("2026-12-30")}, now); err == nil {
		t.Error("a future issue date was accepted")
	}
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2025-10"), Result: ResultBDL}, now); err == nil {
		t.Error("a dose before monitoring started was accepted")
	}
}

// Trap 20: one person typed two ways splits their dose.
func TestLookAlikeWorkerRefused(t *testing.T) {
	r := New()
	addWorker(t, r, "Asha Rao", "TLD-0042", CategoryWorker, "2026-01")
	_, _, err := r.PutWorker(Worker{Name: "asha  rao.", BadgeNo: "X", Category: CategoryWorker, StartMonth: mustMonth("2026-01")}, false, now)
	var la *LookAlikeError
	if !errors.As(err, &la) {
		t.Fatalf("look-alike accepted: %v", err)
	}
	if _, _, err := r.PutWorker(Worker{Name: "Someone Else", BadgeNo: "tld 0042", Category: CategoryWorker, StartMonth: mustMonth("2026-01")}, true, now); err == nil {
		t.Error("a second worker with the same badge was accepted")
	}
	if _, _, err := r.PutWorker(Worker{Name: "Asha Rao", BadgeNo: "TLD-0043", Category: CategoryWorker, StartMonth: mustMonth("2026-01")}, true, now); err != nil {
		t.Fatalf("confirmed distinct person refused: %v", err)
	}
	if len(r.LookAlikes()) != 1 {
		t.Error("the confirmed pair is not listed as look-alikes")
	}
}

// Trap 15: a relaxed limit leaves a trace and clears the confirmation.
func TestLimitChangeIsLoggedAndClearsConfirmation(t *testing.T) {
	r := New()
	if !r.Settings.Draft() {
		t.Fatal("a new register's limits read as confirmed")
	}
	if err := r.ConfirmLimits("Dr RSO", now); err != nil {
		t.Fatal(err)
	}
	s := r.Settings
	s.Limits.WorkerYear = MSv(50)
	if err := r.PutSettings(s, now); err != nil {
		t.Fatal(err)
	}
	if !r.Settings.Draft() {
		t.Error("confirmation survived a limit change")
	}
	found := false
	for _, c := range r.Changes {
		found = found || strings.Contains(c.What, "from 30.00 mSv to 50.00 mSv")
	}
	if !found {
		t.Errorf("limit change not logged: %+v", r.Changes)
	}
	s.Limits.WorkerYear = 0
	if err := r.PutSettings(s, now); err == nil {
		t.Error("a zero limit was accepted")
	}
	s.Limits.WorkerYear = MSv(30)
	s.BadgeMonths = 5
	if err := r.PutSettings(s, now); err == nil {
		t.Error("a 5-month badge period was accepted")
	}
}

func TestSummaryIsDraftUntilConfirmed(t *testing.T) {
	r := New()
	w := addWorker(t, r, "A", "1", CategoryWorker, "2026-01")
	if !r.YearSummary(w, 2026, today()).Draft {
		t.Error("summary not draft")
	}
	r.ConfirmLimits("RSO", now)
	if r.YearSummary(w, 2026, today()).Draft {
		t.Error("summary still draft after confirmation")
	}
}

func TestLoadedFileChecks(t *testing.T) {
	r := New()
	if err := r.CheckLoaded(); err != nil {
		t.Fatal(err)
	}
	r.Tool = ""
	if err := r.CheckLoaded(); err == nil {
		t.Error("a file without the tool tag was accepted")
	}
	r = New()
	addWorker(t, r, "A", "1", CategoryWorker, "2026-01")
	r.Workers = append(r.Workers, r.Workers[0])
	if err := r.CheckLoaded(); err == nil {
		t.Error("a repeated id was accepted")
	}
}

// A badge that never reports an organ dose must not read as within that limit.
func TestUnmeasuredOrganIsNotWithin(t *testing.T) {
	r := New()
	w := addWorker(t, r, "A", "1", CategoryWorker, "2026-01")
	if _, err := r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-01"), Result: ResultReported, WholeBody: MSv(1)}, now); err != nil {
		t.Fatal(err)
	}
	c := check(t, r.YearSummary(w, 2026, today()), "Lens of the eye")
	if c.Status != StatusIncomplete || !strings.HasPrefix(c.Text, "Not measured") {
		t.Errorf("unmeasured lens: %s %s", c.Status, c.Text)
	}
}
