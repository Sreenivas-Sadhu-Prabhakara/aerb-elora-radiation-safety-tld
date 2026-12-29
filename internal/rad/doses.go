package rad

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Check statuses. There is deliberately no status that reads "all clear" on
// incomplete records: a month with no dose on record, or a lost badge, makes a
// total a floor, and a floor under the limit proves nothing.
const (
	StatusOver       = "over"
	StatusWithin     = "within"
	StatusIncomplete = "incomplete"
)

// Check is one dose total held against one limit.
type Check struct {
	Name   string `json:"name"`
	Rule   string `json:"rule"`
	Total  Dose   `json:"total"`
	Limit  Dose   `json:"limit"`
	Status string `json:"status"`
	Text   string `json:"text"`
}

// PeriodRow is one effective dose record shown in a summary.
type PeriodRow struct {
	EntryID   int    `json:"entryId"`
	Period    string `json:"period"`
	Result    string `json:"result"`
	WholeBody Dose   `json:"wholeBody"`
	Lens      *Dose  `json:"lens"`
	Skin      *Dose  `json:"skin"`
	Extremity *Dose  `json:"extremity"`
	Category  string `json:"category"`
}

// Summary is one worker's dose position for one calendar year.
type Summary struct {
	WorkerID     int         `json:"workerId"`
	Name         string      `json:"name"`
	BadgeNo      string      `json:"badgeNo"`
	Year         int         `json:"year"`
	Category     string      `json:"category"`
	CategoryNote string      `json:"categoryNote"`
	Periods      []PeriodRow `json:"periods"`
	Missing      []string    `json:"missing"` // month ranges with no dose record
	Lost         []string    `json:"lost"`    // month ranges whose badge was lost or not read
	Checks       []Check     `json:"checks"`
	Pregnancy    *Check      `json:"pregnancy"`
	Draft        bool        `json:"draft"`
	Worst        string      `json:"worst"`
}

type coverage struct {
	byMonth map[int]string // month index → result
	entries []BadgeEntry
}

func (r *Register) coverageFor(workerID int) coverage {
	c := coverage{byMonth: map[int]string{}}
	for _, b := range r.EffectiveBadges() {
		if b.WorkerID != workerID || b.Kind != BadgeDose {
			continue
		}
		c.entries = append(c.entries, b)
		for i := 0; i < b.PeriodMonths; i++ {
			c.byMonth[b.PeriodStart.Add(i).Index()] = b.Result
		}
	}
	sort.Slice(c.entries, func(i, j int) bool { return c.entries[i].PeriodStart.Index() < c.entries[j].PeriodStart.Index() })
	return c
}

// expectedUntil is the first month for which no dose can be expected yet: the
// start of the monitoring period that today falls in.
func (r *Register) expectedUntil(today Date) Month {
	return AlignedPeriodStart(today.MonthOf(), r.Settings.BadgeMonths)
}

// gaps lists, within [from, to], the months the worker was monitored that have
// ended, split into those with no dose record and those with a lost badge.
func (r *Register) gaps(w Worker, c coverage, from, to Month, today Date) (missing, lost []int) {
	until := r.expectedUntil(today).Index()
	for i := from.Index(); i <= to.Index(); i++ {
		m := MonthFromIndex(i)
		if !w.Active(m) || i >= until {
			continue
		}
		switch c.byMonth[i] {
		case "":
			missing = append(missing, i)
		case ResultLost:
			lost = append(lost, i)
		}
	}
	return missing, lost
}

// Ranges turns month indexes into "2026-01 to 2026-03, 2026-07".
func Ranges(idx []int) []string {
	out := []string{}
	for i := 0; i < len(idx); {
		j := i
		for j+1 < len(idx) && idx[j+1] == idx[j]+1 {
			j++
		}
		if i == j {
			out = append(out, MonthFromIndex(idx[i]).String())
		} else {
			out = append(out, MonthFromIndex(idx[i]).String()+" to "+MonthFromIndex(idx[j]).String())
		}
		i = j + 1
	}
	return out
}

func judge(name, rule string, total, limit Dose, gaps []string) Check {
	c := Check{Name: name, Rule: rule, Total: total, Limit: limit}
	switch {
	case total > limit:
		c.Status = StatusOver
		c.Text = fmt.Sprintf("OVER THE LIMIT: %s mSv recorded against a limit of %s mSv.", total, limit)
		if len(gaps) > 0 {
			c.Text += " The records are also incomplete (" + strings.Join(gaps, "; ") + "), so the true total may be higher."
		}
	case len(gaps) > 0:
		c.Status = StatusIncomplete
		c.Text = fmt.Sprintf("At least %s mSv against a limit of %s mSv, but %s — this tool cannot say whether the limit was kept.", total, limit, strings.Join(gaps, "; "))
	default:
		c.Status = StatusWithin
		c.Text = fmt.Sprintf("%s mSv recorded against a limit of %s mSv: not exceeded on the records held.", total, limit)
	}
	return c
}

// notYetDue lists, within [from, to], the monitored months in the current
// monitoring period or later. No dose can be on record for them yet, so a
// total that includes them is a floor, not a verdict.
func (r *Register) notYetDue(w Worker, from, to Month, today Date) []string {
	var out []int
	for i := max(from.Index(), r.expectedUntil(today).Index()); i <= to.Index(); i++ {
		if w.Active(MonthFromIndex(i)) {
			out = append(out, i)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return []string{"no dose can be on record yet for " + strings.Join(Ranges(out), ", ") + ": the period has not ended"}
}

func gapText(missing, lost []int) []string {
	var out []string
	if len(missing) > 0 {
		out = append(out, "no dose is on record for "+strings.Join(Ranges(missing), ", "))
	}
	if len(lost) > 0 {
		out = append(out, "the badge was lost or not read for "+strings.Join(Ranges(lost), ", "))
	}
	return out
}

// YearSummary works out one worker's dose against every limit for a
// calendar year, as of today.
func (r *Register) YearSummary(w Worker, year int, today Date) Summary {
	lim := r.Settings.Limits
	c := r.coverageFor(w.ID)
	s := Summary{WorkerID: w.ID, Name: w.Name, BadgeNo: w.BadgeNo, Year: year, Draft: r.Settings.Draft(), Periods: []PeriodRow{}, Checks: []Check{}}

	jan, dec := Month{Year: year, Month: time.January}, Month{Year: year, Month: time.December}
	missing, lost := r.gaps(w, c, jan, dec, today)
	s.Missing, s.Lost = Ranges(missing), Ranges(lost)
	yearGaps := append(gapText(missing, lost), r.notYetDue(w, jan, dec, today)...)

	var wb Dose
	var lens, skin, ext Dose
	unmeasured := map[string][]string{}
	categories := map[string]bool{}
	reported := 0
	for _, b := range c.entries {
		if b.PeriodStart.Year != year {
			continue
		}
		categories[b.Category] = true
		s.Periods = append(s.Periods, PeriodRow{EntryID: b.ID, Period: b.PeriodLabel(), Result: b.Result, WholeBody: b.WholeBody, Lens: b.Lens, Skin: b.Skin, Extremity: b.Extremity, Category: b.Category})
		wb += b.WholeBody
		if b.Result != ResultReported {
			continue
		}
		reported++
		for _, part := range []struct {
			name string
			v    *Dose
			sum  *Dose
		}{{"lens", b.Lens, &lens}, {"skin", b.Skin, &skin}, {"extremity", b.Extremity, &ext}} {
			if part.v == nil {
				unmeasured[part.name] = append(unmeasured[part.name], b.PeriodLabel())
			} else {
				*part.sum += *part.v
			}
		}
	}
	// A roster now saying trainee counts for past years too: nobody becomes
	// younger, so it can only correct a mistake, and it can only tighten.
	if len(categories) == 0 || year == today.Year || w.Category == CategoryTrainee {
		categories[w.Category] = true
	}
	s.Category = CategoryWorker
	if categories[CategoryTrainee] {
		s.Category = CategoryTrainee
		if categories[CategoryWorker] {
			s.CategoryNote = "This person is recorded both as a trainee and as a worker for this year (in the dose records or on the roster now): the stricter trainee limits are applied to the whole year."
		}
	}

	rule := "AERB general dose limits, " + SourceDoseLimits
	if s.Category == CategoryTrainee {
		s.Checks = append(s.Checks, judge("Whole body (effective dose), the year — apprentice/trainee aged 16 to 18", rule, wb, lim.TraineeYear, yearGaps))
	} else {
		s.Checks = append(s.Checks, judge("Whole body (effective dose), the year", rule, wb, lim.WorkerYear, yearGaps))
		s.Checks = append(s.Checks, r.fiveYear(w, c, year, today))
	}
	organ := func(name, key string, total, worker, trainee Dose) {
		limit := worker
		if s.Category == CategoryTrainee {
			limit = trainee
		}
		g := append([]string{}, yearGaps...)
		p := unmeasured[key]
		if len(p) > 0 && len(p) == reported && total == 0 {
			c := judge(name, rule, total, limit, []string{"not measured"})
			c.Text = fmt.Sprintf("Not measured: no %s dose was reported for any period this year, so this tool cannot judge the %s mSv limit. Ask your RSO whether this person needs a %s dosimeter.", key, limit, key)
			s.Checks = append(s.Checks, c)
			return
		}
		if len(p) > 0 {
			g = append(g, "the report gave no "+key+" dose for "+strings.Join(p, ", "))
		}
		s.Checks = append(s.Checks, judge(name, rule, total, limit, g))
	}
	organ("Lens of the eye, the year", "lens", lens, lim.WorkerLens, lim.TraineeLens)
	organ("Skin, the year", "skin", skin, lim.WorkerSkin, lim.TraineeSkin)
	organ("Hands and feet, the year", "extremity", ext, lim.WorkerExtremity, lim.TraineeExtremity)

	if !w.PregnancyDeclared.Zero() {
		p := r.pregnancy(w, c, today)
		s.Pregnancy = &p
	}
	s.Worst = worst(s)
	return s
}

func worst(s Summary) string {
	all := append([]Check{}, s.Checks...)
	if s.Pregnancy != nil {
		all = append(all, *s.Pregnancy)
	}
	w := StatusWithin
	for _, c := range all {
		if c.Status == StatusOver {
			return StatusOver
		}
		if c.Status == StatusIncomplete {
			w = StatusIncomplete
		}
	}
	return w
}

// fiveYear is the whole-body total over the five calendar years ending with
// the given one: AERB's 20 mSv a year averaged on a sliding scale of five years.
func (r *Register) fiveYear(w Worker, c coverage, year int, today Date) Check {
	from := Month{Year: year - 4, Month: time.January}
	to := Month{Year: year, Month: time.December}
	var total Dose
	for _, b := range c.entries {
		if b.PeriodStart.Year >= year-4 && b.PeriodStart.Year <= year {
			total += b.WholeBody
		}
	}
	missing, lost := r.gaps(w, c, from, to, today)
	g := append(gapText(missing, lost), r.notYetDue(w, from, to, today)...)
	if w.StartMonth.Index() > from.Index() {
		g = append(g, fmt.Sprintf("doses received before monitoring started here (%s) are not in this register — add them from the worker's dose history and set the first monitored month earlier", w.StartMonth))
	}
	name := fmt.Sprintf("Whole body, five consecutive years %d–%d (20 mSv a year averaged)", year-4, year)
	return judge(name, "AERB general dose limits, sliding five-year average, "+SourceDoseLimits, total, r.Settings.Limits.WorkerFiveYear, g)
}

// pregnancy totals the whole-body badge readings from the declared date to the
// end of the pregnancy (or today). A monitoring period that began before the
// declaration is counted in full, because a badge reading cannot be split by
// date: this can only overstate, never understate. The badge reading is a
// stand-in for the dose to the embryo or foetus; the RSO assesses the real one.
func (r *Register) pregnancy(w Worker, c coverage, today Date) Check {
	from := w.PregnancyDeclared.MonthOf()
	to := today.MonthOf()
	if !w.PregnancyEnded.Zero() && w.PregnancyEnded.Before(today) {
		to = w.PregnancyEnded.MonthOf()
	}
	var total Dose
	for _, b := range c.entries {
		if b.overlaps(from, to.Index()-from.Index()+1) {
			total += b.WholeBody
		}
	}
	missing, lost := r.gaps(w, c, from, to, today)
	g := gapText(missing, lost)
	if to.Index() >= r.expectedUntil(today).Index() {
		g = append(g, "the badge for the current period has not been read yet")
	}
	name := fmt.Sprintf("Declared pregnancy, from %s (whole-body badge readings as a stand-in for the dose to the embryo/foetus)", w.PregnancyDeclared)
	ck := judge(name, "AERB general dose limits: 1 mSv to the embryo/foetus for the remainder of the pregnancy, "+SourceDoseLimits, total, r.Settings.Limits.Pregnancy, g)
	ck.Text += " A period that began before the declaration is counted in full."
	return ck
}

// Summaries is every worker's summary for a year, worst first.
func (r *Register) Summaries(year int, today Date) []Summary {
	out := []Summary{}
	jan := Month{Year: year, Month: time.January}
	dec := Month{Year: year, Month: time.December}
	for _, w := range r.Workers {
		active := false
		for i := jan.Index(); i <= dec.Index(); i++ {
			active = active || w.Active(MonthFromIndex(i))
		}
		if !active {
			continue
		}
		out = append(out, r.YearSummary(w, year, today))
	}
	rank := map[string]int{StatusOver: 0, StatusIncomplete: 1, StatusWithin: 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Worst] < rank[out[j].Worst] })
	return out
}
