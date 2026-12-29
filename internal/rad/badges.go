package rad

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// TLD log entry kinds.
const (
	BadgeIssued   = "issued"   // badge handed to the worker for a period
	BadgeReturned = "returned" // badge sent back to the TLD service for reading
	BadgeDose     = "dose"     // the dose the service reported for the period
	BadgeVoid     = "void"     // a correction that cancels the entry it supersedes
)

// Dose results.
const (
	ResultReported = "reported" // the service reported a dose (which may be 0)
	ResultBDL      = "bdl"      // below the detection limit: counted as 0 and shown as such
	ResultLost     = "lost"     // badge lost, damaged or not read: the dose is unknown
)

// BadgeEntry is one line of the append-only TLD log.
//
// RecordedAt is set by the tool when the entry is saved and cannot be chosen.
// Date is the user's own date for the event: the day the badge was handed out
// or sent back, or the date on the dose report. Category and PeriodMonths are
// snapshots taken when the entry is recorded, so a later change to the worker
// or to the badge period cannot restate what was recorded.
type BadgeEntry struct {
	ID           int       `json:"id"`
	RecordedAt   time.Time `json:"recordedAt"`
	Kind         string    `json:"kind"`
	WorkerID     int       `json:"workerId"`
	Category     string    `json:"category"`
	PeriodStart  Month     `json:"periodStart"`
	PeriodMonths int       `json:"periodMonths"`
	Date         Date      `json:"date"`

	Result    string `json:"result"`
	WholeBody Dose   `json:"wholeBody"`
	Lens      *Dose  `json:"lens"`
	Skin      *Dose  `json:"skin"`
	Extremity *Dose  `json:"extremity"`

	ReportRef  string `json:"reportRef"`
	Note       string `json:"note"`
	Supersedes int    `json:"supersedes"`
	Reason     string `json:"reason"`
}

// PeriodEnd is the last month of the entry's monitoring period.
func (b BadgeEntry) PeriodEnd() Month { return b.PeriodStart.Add(b.PeriodMonths - 1) }

// PeriodLabel is e.g. "2026-01 to 2026-03".
func (b BadgeEntry) PeriodLabel() string {
	if b.PeriodMonths <= 1 {
		return b.PeriodStart.String()
	}
	return b.PeriodStart.String() + " to " + b.PeriodEnd().String()
}

func (b BadgeEntry) overlaps(start Month, months int) bool {
	return b.PeriodStart.Index() <= start.Add(months-1).Index() && start.Index() <= b.PeriodEnd().Index()
}

// supersededBadges maps an id to the id of the entry that replaced it.
func (r *Register) supersededBadges() map[int]int {
	out := map[int]int{}
	for _, b := range r.Badges {
		if b.Supersedes != 0 {
			out[b.Supersedes] = b.ID
		}
	}
	return out
}

// EffectiveBadges are the TLD log entries in force. Replacement is by
// reference, never by position, so a correction recorded months late gives
// exactly the same totals as one recorded the same day.
func (r *Register) EffectiveBadges() []BadgeEntry {
	gone := r.supersededBadges()
	out := []BadgeEntry{}
	for _, b := range r.Badges {
		if b.Kind != BadgeVoid && gone[b.ID] == 0 {
			out = append(out, b)
		}
	}
	return out
}

// SupersededBy reports which entry replaced the given one, or 0.
func (r *Register) SupersededBy(id int) int { return r.supersededBadges()[id] }

// AlignedPeriodStart is the start of the monitoring period that contains m,
// for periods of the given length counted from January.
func AlignedPeriodStart(m Month, months int) Month {
	if months < 1 {
		months = 1
	}
	return Month{Year: m.Year, Month: time.Month((int(m.Month)-1)/months*months + 1)}
}

// AppendBadge records a badge issue, a return, a dose, or — with Supersedes
// set — a correction or void of an earlier entry. Nothing in the log is ever
// changed or removed.
func (r *Register) AppendBadge(in BadgeEntry, now time.Time) (BadgeEntry, error) {
	in.ReportRef = strings.TrimSpace(in.ReportRef)
	in.Note = strings.TrimSpace(in.Note)
	in.Reason = strings.TrimSpace(in.Reason)
	today := DateOf(now)
	in.PeriodMonths = r.Settings.BadgeMonths
	oldCategory := ""

	if in.Supersedes != 0 {
		var old *BadgeEntry
		for i := range r.Badges {
			if r.Badges[i].ID == in.Supersedes {
				old = &r.Badges[i]
			}
		}
		if old == nil || old.Kind == BadgeVoid {
			return BadgeEntry{}, fmt.Errorf("there is no TLD entry #%d to correct", in.Supersedes)
		}
		if by := r.SupersededBy(old.ID); by != 0 {
			return BadgeEntry{}, fmt.Errorf("entry #%d was already corrected by #%d: correct that one instead", old.ID, by)
		}
		if in.Reason == "" {
			return BadgeEntry{}, errors.New("a correction needs a reason: say what was wrong")
		}
		if in.Kind != BadgeVoid && in.Kind != old.Kind {
			return BadgeEntry{}, fmt.Errorf("entry #%d is a %s record: a correction must be the same kind, or a void", old.ID, old.Kind)
		}
		in.WorkerID = old.WorkerID
		oldCategory = old.Category
		in.PeriodMonths = old.PeriodMonths
		if in.PeriodStart.Zero() || in.Kind == BadgeVoid {
			in.PeriodStart = old.PeriodStart
		}
	} else if in.Kind == BadgeVoid {
		return BadgeEntry{}, errors.New("a void must name the entry it cancels")
	}

	w, ok := r.Worker(in.WorkerID)
	if !ok {
		return BadgeEntry{}, fmt.Errorf("no worker #%d on the roster", in.WorkerID)
	}
	in.Category = w.Category
	if oldCategory != "" {
		in.Category = oldCategory // a correction keeps the category the original was recorded under
	}

	if in.Kind == BadgeVoid {
		in.Date, in.Result, in.WholeBody, in.Lens, in.Skin, in.Extremity = Date{}, "", 0, nil, nil, nil
		return r.appendBadge(in, now), nil
	}

	if in.PeriodStart.Zero() {
		return BadgeEntry{}, errors.New("choose the monitoring period")
	}
	if AlignedPeriodStart(in.PeriodStart, in.PeriodMonths) != in.PeriodStart {
		return BadgeEntry{}, fmt.Errorf("%s is not the start of a %d-month monitoring period: periods run from January in steps of %d months", in.PeriodStart, in.PeriodMonths, in.PeriodMonths)
	}
	end := in.PeriodStart.Add(in.PeriodMonths - 1)
	if end.Index() < w.StartMonth.Index() || (!w.EndMonth.Zero() && in.PeriodStart.Index() > w.EndMonth.Index()) {
		return BadgeEntry{}, fmt.Errorf("%s was not monitored here during %s (monitored from %s): change the worker's months first if that is wrong", w.Name, in.PeriodStart, w.StartMonth)
	}

	switch in.Kind {
	case BadgeIssued, BadgeReturned:
		in.Result, in.WholeBody, in.Lens, in.Skin, in.Extremity = "", 0, nil, nil, nil
		if in.Date.Zero() {
			return BadgeEntry{}, fmt.Errorf("give the date the badge was %s", in.Kind)
		}
	case BadgeDose:
		if end.Index() >= today.MonthOf().Index() {
			return BadgeEntry{}, fmt.Errorf("the period %s has not ended yet: record its dose once the report arrives", in.PeriodLabel())
		}
		switch in.Result {
		case ResultReported:
			if in.WholeBody < 0 || (in.Lens != nil && *in.Lens < 0) || (in.Skin != nil && *in.Skin < 0) || (in.Extremity != nil && *in.Extremity < 0) {
				return BadgeEntry{}, errors.New("a dose cannot be negative")
			}
		case ResultBDL:
			in.WholeBody, in.Lens, in.Skin, in.Extremity = 0, nil, nil, nil
		case ResultLost:
			in.WholeBody, in.Lens, in.Skin, in.Extremity = 0, nil, nil, nil
		default:
			return BadgeEntry{}, errors.New("say what the report shows: a dose, below detection limit, or badge lost / not read")
		}
	default:
		return BadgeEntry{}, fmt.Errorf("%q is not a TLD log entry kind", in.Kind)
	}
	if in.Date.After(today) {
		return BadgeEntry{}, fmt.Errorf("%s is in the future", in.Date)
	}

	for _, b := range r.EffectiveBadges() {
		if b.ID != in.Supersedes && b.WorkerID == in.WorkerID && b.Kind == in.Kind && b.overlaps(in.PeriodStart, in.PeriodMonths) {
			return BadgeEntry{}, fmt.Errorf("entry #%d already records a badge %s for %s in %s: record a correction of that entry instead of a second one", b.ID, in.Kind, w.Name, b.PeriodLabel())
		}
	}
	return r.appendBadge(in, now), nil
}

func (r *Register) appendBadge(in BadgeEntry, now time.Time) BadgeEntry {
	in.ID = r.newID()
	in.RecordedAt = now.UTC().Truncate(time.Second)
	r.Badges = append(r.Badges, in)
	return in
}
