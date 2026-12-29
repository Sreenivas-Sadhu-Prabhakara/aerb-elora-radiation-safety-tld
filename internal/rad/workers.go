package rad

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Worker categories. AERB sets lower limits for apprentices and trainees aged
// 16 to 18; those over 18 have the occupational worker limits.
const (
	CategoryWorker  = "worker"
	CategoryTrainee = "trainee"
)

// Worker is one monitored radiation worker.
type Worker struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	BadgeNo  string `json:"badgeNo"`
	Category string `json:"category"`
	Role     string `json:"role"`
	// StartMonth is the first month this person was monitored here; EndMonth,
	// if set, the last. Every month in between that has ended is expected to be
	// covered by a dose record.
	StartMonth Month `json:"startMonth"`
	EndMonth   Month `json:"endMonth"`
	// A declared pregnancy brings the 1 mSv limit for the rest of it.
	PregnancyDeclared Date   `json:"pregnancyDeclared"`
	PregnancyEnded    Date   `json:"pregnancyEnded"`
	Note              string `json:"note"`
}

// Active reports whether the worker is monitored in the given month.
func (w Worker) Active(m Month) bool {
	return !w.StartMonth.Zero() && m.Index() >= w.StartMonth.Index() && (w.EndMonth.Zero() || m.Index() <= w.EndMonth.Index())
}

// Worker finds a worker by id.
func (r *Register) Worker(id int) (Worker, bool) {
	for _, w := range r.Workers {
		if w.ID == id {
			return w, true
		}
	}
	return Worker{}, false
}

// LookAlikeError is returned when a new or edited worker's name matches
// another's once case, spaces and punctuation are removed. Two rows for one
// person would split their dose in two and each half could read as within the
// limit. The caller may confirm they are different people.
type LookAlikeError struct {
	Name  string
	Other Worker
}

func (e *LookAlikeError) Error() string {
	return fmt.Sprintf("%q looks like %q (badge %s), already on the roster. If they are one person, edit that row instead; if they are two people, tick \"they are different people\" and save again",
		e.Name, e.Other.Name, e.Other.BadgeNo)
}

// PutWorker adds (ID 0) or edits a worker. A badge number already held by
// someone else is refused outright. A category change does not alter doses
// already recorded: each dose entry keeps the category it was recorded under,
// and a year is judged against the strictest category seen in it.
func (r *Register) PutWorker(in Worker, distinct bool, now time.Time) (Worker, []string, error) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.BadgeNo = strings.TrimSpace(in.BadgeNo)
	in.Role = strings.TrimSpace(in.Role)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" {
		return Worker{}, nil, errors.New("type the worker's name")
	}
	if in.Category != CategoryWorker && in.Category != CategoryTrainee {
		return Worker{}, nil, errors.New("choose the category: radiation worker, or apprentice/trainee aged 16 to 18")
	}
	if in.StartMonth.Zero() {
		return Worker{}, nil, errors.New("give the month monitoring started here")
	}
	if !in.EndMonth.Zero() && in.EndMonth.Index() < in.StartMonth.Index() {
		return Worker{}, nil, errors.New("the last monitored month is before the first")
	}
	if in.PregnancyDeclared.Zero() && !in.PregnancyEnded.Zero() {
		return Worker{}, nil, errors.New("a pregnancy end date needs the date it was declared")
	}
	if !in.PregnancyEnded.Zero() && in.PregnancyEnded.Before(in.PregnancyDeclared) {
		return Worker{}, nil, errors.New("the pregnancy ends before it was declared")
	}
	if in.PregnancyDeclared.After(DateOf(now)) {
		return Worker{}, nil, errors.New("a pregnancy cannot be declared on a future date")
	}
	if k := Key(in.BadgeNo); k != "" {
		for _, w := range r.Workers {
			if w.ID != in.ID && Key(w.BadgeNo) == k {
				return Worker{}, nil, fmt.Errorf("badge %q is already issued to %s", in.BadgeNo, w.Name)
			}
		}
	}
	if !distinct {
		for _, w := range r.Workers {
			if w.ID != in.ID && Key(w.Name) == Key(in.Name) {
				return Worker{}, nil, &LookAlikeError{Name: in.Name, Other: w}
			}
		}
	}
	if in.ID == 0 {
		in.ID = r.newID()
		r.Workers = append(r.Workers, in)
		r.logChange(now, "Worker #%d added (%s)", in.ID, in.Category)
		return in, nil, nil
	}
	for i, w := range r.Workers {
		if w.ID != in.ID {
			continue
		}
		var notes []string
		if w.Category != in.Category {
			n := 0
			for _, b := range r.EffectiveBadges() {
				if b.WorkerID == w.ID && b.Kind == BadgeDose {
					n++
				}
			}
			if n > 0 {
				notes = append(notes, fmt.Sprintf("%d dose record(s) keep the category %q they were recorded under; each year is judged against the strictest category in it", n, w.Category))
			}
		}
		r.Workers[i] = in
		// Names are personal data: the change log records which fields changed, not their values.
		r.logChange(now, "Worker #%d edited: %s", in.ID, describeWorkerChange(w, in))
		return in, notes, nil
	}
	return Worker{}, nil, fmt.Errorf("no worker #%d on the roster", in.ID)
}

func describeWorkerChange(a, b Worker) string {
	var parts []string
	if a.Name != b.Name {
		parts = append(parts, "name")
	}
	if a.BadgeNo != b.BadgeNo {
		parts = append(parts, "badge number")
	}
	if a.Category != b.Category {
		parts = append(parts, fmt.Sprintf("category %s → %s", a.Category, b.Category))
	}
	if a.StartMonth != b.StartMonth || a.EndMonth != b.EndMonth {
		parts = append(parts, fmt.Sprintf("monitored months %s..%s → %s..%s", a.StartMonth, a.EndMonth, b.StartMonth, b.EndMonth))
	}
	if a.PregnancyDeclared != b.PregnancyDeclared || a.PregnancyEnded != b.PregnancyEnded {
		parts = append(parts, fmt.Sprintf("pregnancy dates %s..%s → %s..%s", a.PregnancyDeclared, a.PregnancyEnded, b.PregnancyDeclared, b.PregnancyEnded))
	}
	if a.Role != b.Role || a.Note != b.Note {
		parts = append(parts, "role or note")
	}
	if len(parts) == 0 {
		return "no change"
	}
	return strings.Join(parts, "; ")
}

// LookAlikes lists pairs of workers whose names match once case, spaces and
// punctuation are removed, kept on the roster after a "different people"
// confirmation, so they are always shown side by side.
func (r *Register) LookAlikes() [][2]int {
	var out [][2]int
	for i := range r.Workers {
		for j := i + 1; j < len(r.Workers); j++ {
			if Key(r.Workers[i].Name) == Key(r.Workers[j].Name) {
				out = append(out, [2]int{r.Workers[i].ID, r.Workers[j].ID})
			}
		}
	}
	if out == nil {
		out = [][2]int{}
	}
	return out
}
