package rad

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Board levels, worst first.
const (
	LevelOverdue = "overdue" // past its date, or needed now
	Level30      = "d30"     // due within 30 days
	Level60      = "d60"     // within 60
	Level90      = "d90"     // within 90
	LevelNoDate  = "nodate"  // nothing recorded to judge by
	LevelOK      = "ok"      // more than 90 days away
	LevelInfo    = "info"    // worth knowing, not a deadline
)

// Tiers are the reminder windows the catalog entry names: 90, 60 and 30 days.
var Tiers = []int{90, 60, 30}

var levelRank = map[string]int{LevelOverdue: 0, Level30: 1, Level60: 2, Level90: 3, LevelNoDate: 4, LevelInfo: 5, LevelOK: 6}

// BoardItem is one line of the due dashboard.
type BoardItem struct {
	Level    string `json:"level"`
	Area     string `json:"area"` // licence, qa, vault, badge, dose
	Subject  string `json:"subject"`
	What     string `json:"what"`
	Due      Date   `json:"due"`
	DaysLeft int    `json:"daysLeft"`
}

// Board is the whole due dashboard as of a day.
type Board struct {
	AsOf   Date           `json:"asOf"`
	Items  []BoardItem    `json:"items"`
	Counts map[string]int `json:"counts"`
	Empty  bool           `json:"empty"`
	Draft  bool           `json:"draft"`
}

// LevelFor places a due date in a tier. A date is good through the whole of
// that day: the day itself reads 0 days left and is not yet overdue.
func LevelFor(due, today Date) (string, int) {
	if due.Zero() {
		return LevelNoDate, 0
	}
	days := today.DaysUntil(due)
	switch {
	case days < 0:
		return LevelOverdue, days
	case days <= 30:
		return Level30, days
	case days <= 60:
		return Level60, days
	case days <= 90:
		return Level90, days
	}
	return LevelOK, days
}

// BuildBoard lists everything that is due, overdue, missing or over a limit.
// An empty register is reported as empty, never as "nothing due".
// integrity maps a vault id to the result of re-hashing its stored file
// (IntegrityOK, IntegrityMissing or IntegrityAltered); nil skips that check.
func (r *Register) BuildBoard(today Date, integrity map[int]string) Board {
	b := Board{AsOf: today, Items: []BoardItem{}, Counts: map[string]int{}, Draft: r.Settings.Draft()}
	add := func(it BoardItem) { b.Items = append(b.Items, it) }

	activeMachines := 0
	for _, m := range r.Machines {
		if m.Retired {
			continue
		}
		activeMachines++
		name := m.Name()
		if m.LicenceExpires.Zero() {
			add(BoardItem{Level: LevelNoDate, Area: "licence", Subject: name, What: "No e-LORA licence expiry recorded: type in the date printed on the licence"})
		} else {
			lv, d := LevelFor(m.LicenceExpires, today)
			what := "e-LORA licence " + m.LicenceNo + " expires"
			if lv == LevelOverdue {
				what = "e-LORA licence " + m.LicenceNo + " EXPIRED"
			}
			add(BoardItem{Level: lv, Area: "licence", Subject: name, What: strings.Replace(what, "  ", " ", 1), Due: m.LicenceExpires, DaysLeft: d})
		}
		qa := r.QA(m)
		if qa.DueNow {
			add(BoardItem{Level: LevelOverdue, Area: "qa", Subject: name, What: "QA test needed now: " + qa.Why})
		} else {
			lv, d := LevelFor(qa.Due, today)
			add(BoardItem{Level: lv, Area: "qa", Subject: name, What: "Next QA test due (" + qa.Why + ")", Due: qa.Due, DaysLeft: d})
		}
	}

	for _, v := range r.Vault {
		if v.Retired {
			continue
		}
		subject := VaultKinds[v.Kind] + ": " + v.Title
		if st := integrity[v.ID]; st != "" && st != IntegrityOK {
			add(BoardItem{Level: LevelOverdue, Area: "vault", Subject: subject, What: "The stored file is " + strings.ToUpper(integrity[v.ID]) + ": restore it from your backup"})
		}
		if !v.ExpiresOn.Zero() {
			lv, d := LevelFor(v.ExpiresOn, today)
			add(BoardItem{Level: lv, Area: "vault", Subject: subject, What: "Document expires", Due: v.ExpiresOn, DaysLeft: d})
		}
	}
	for _, gap := range r.VaultGaps() {
		add(BoardItem{Level: LevelInfo, Area: "vault", Subject: gap[0], What: gap[1]})
	}

	r.badgeItems(today, add)

	// Last year too: its Oct–Dec dose report only arrives in the new year.
	pregnancySeen := map[int]bool{}
	for _, year := range []int{today.Year - 1, today.Year} {
		for _, s := range r.Summaries(year, today) {
			for _, c := range s.Checks {
				if c.Status == StatusOver {
					add(BoardItem{Level: LevelOverdue, Area: "dose", Subject: s.Name, What: fmt.Sprintf("%d — %s: %s", year, c.Name, c.Text)})
				}
			}
			if p := s.Pregnancy; p != nil && !pregnancySeen[s.WorkerID] {
				pregnancySeen[s.WorkerID] = true
				if p.Status == StatusOver {
					add(BoardItem{Level: LevelOverdue, Area: "dose", Subject: s.Name, What: p.Name + ": " + p.Text})
				}
			}
		}
	}

	b.Empty = activeMachines == 0 && len(r.Workers) == 0
	sort.SliceStable(b.Items, func(i, j int) bool {
		a, c := b.Items[i], b.Items[j]
		if levelRank[a.Level] != levelRank[c.Level] {
			return levelRank[a.Level] < levelRank[c.Level]
		}
		return a.DaysLeft < c.DaysLeft
	})
	for _, it := range b.Items {
		b.Counts[it.Level]++
	}
	return b
}

// badgeItems lists, per active worker: a badge not issued for the current
// period; for ended periods, a badge not sent back or a dose report not yet
// recorded; and any monitored months with nothing on record at all.
func (r *Register) badgeItems(today Date, add func(BoardItem)) {
	months := r.Settings.BadgeMonths
	current := r.expectedUntil(today)
	eff := r.EffectiveBadges()
	has := func(workerID int, kind string, start Month, n int) bool {
		for _, b := range eff {
			if b.WorkerID == workerID && b.Kind == kind && b.overlaps(start, n) {
				return true
			}
		}
		return false
	}
	for _, w := range r.Workers {
		label := w.Name
		if w.BadgeNo != "" {
			label += " (badge " + w.BadgeNo + ")"
		}
		if w.Active(current) || w.Active(current.Add(months-1)) {
			if !has(w.ID, BadgeIssued, current, months) {
				add(BoardItem{Level: LevelOverdue, Area: "badge", Subject: label, What: fmt.Sprintf("No badge recorded as issued for the current period starting %s", current)})
			}
		}
		c := r.coverageFor(w.ID)
		var awaiting, notBack []string
		// Ended periods in the last two years that have an issued badge but no dose.
		for p := AlignedPeriodStart(current.Add(-24), months); p.Index() < current.Index(); p = p.Add(months) {
			if !w.Active(p) && !w.Active(p.Add(months-1)) {
				continue
			}
			if c.byMonth[p.Index()] != "" || !has(w.ID, BadgeIssued, p, months) {
				continue
			}
			if has(w.ID, BadgeReturned, p, months) {
				awaiting = append(awaiting, p.String())
			} else {
				notBack = append(notBack, p.String())
			}
		}
		if len(notBack) > 0 {
			add(BoardItem{Level: LevelOverdue, Area: "badge", Subject: label, What: "Badge not recorded as sent back for the period(s) starting " + strings.Join(notBack, ", ")})
		}
		if len(awaiting) > 0 {
			add(BoardItem{Level: LevelInfo, Area: "badge", Subject: label, What: "Badge sent back, dose report not yet recorded, for the period(s) starting " + strings.Join(awaiting, ", ")})
		}
		start := w.StartMonth
		end := current.Add(-1)
		missing, lost := r.gaps(w, c, start, end, today)
		if len(missing) > 0 {
			add(BoardItem{Level: LevelOverdue, Area: "dose", Subject: label, What: "No dose on record for " + strings.Join(Ranges(missing), ", ") + ": totals for these months are unknown"})
		}
		if len(lost) > 0 {
			add(BoardItem{Level: LevelNoDate, Area: "dose", Subject: label, What: "Badge lost or not read for " + strings.Join(Ranges(lost), ", ") + ": ask your RSO and TLD service how to account for the dose, and record it as a correction"})
		}
	}
}

// Today is the machine's current calendar day.
func Today() Date { return DateOf(time.Now()) }
