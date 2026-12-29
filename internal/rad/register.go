package rad

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// ToolTag marks a data file as this tool's, so another program's JSON file is
// refused on open instead of being read as an empty register and overwritten.
const ToolTag = "aerb-elora-radiation-safety-tld/v1"

// Register is the whole of one facility's data.
//
// Machines and workers are master data and can be edited; every edit is
// written to Changes. The TLD log, the machine QA/repair log and the vault are
// append-only: there is no edit and no delete, and a correction is a new entry
// that names the one it supersedes and why. Every total is derived by
// replaying those logs; no running total is stored anywhere.
type Register struct {
	Tool       string         `json:"tool"`
	Settings   Settings       `json:"settings"`
	Machines   []Machine      `json:"machines"`
	Workers    []Worker       `json:"workers"`
	Badges     []BadgeEntry   `json:"badges"`
	MachineLog []MachineEvent `json:"machineLog"`
	Vault      []VaultDoc     `json:"vault"`
	Changes    []Change       `json:"changes"`
	NextID     int            `json:"nextId"`
}

// Change is one line of the master-data change log.
type Change struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
}

// New starts an empty register.
func New() *Register {
	r := &Register{Tool: ToolTag, Settings: DefaultSettings(), NextID: 1}
	r.Normalise()
	return r
}

// Normalise replaces nil lists so the interface always gets arrays. It never
// repairs log content.
func (r *Register) Normalise() {
	if r.Machines == nil {
		r.Machines = []Machine{}
	}
	if r.Workers == nil {
		r.Workers = []Worker{}
	}
	if r.Badges == nil {
		r.Badges = []BadgeEntry{}
	}
	if r.MachineLog == nil {
		r.MachineLog = []MachineEvent{}
	}
	if r.Vault == nil {
		r.Vault = []VaultDoc{}
	}
	if r.Changes == nil {
		r.Changes = []Change{}
	}
	if r.NextID < 1 {
		r.NextID = 1
	}
}

// CheckLoaded refuses a file that is not this tool's or whose ids clash.
func (r *Register) CheckLoaded() error {
	if r.Tool != ToolTag {
		return fmt.Errorf("this file is not a register written by this tool (its tool tag is %q)", r.Tool)
	}
	seen := map[int]bool{}
	note := func(id int) error {
		if id <= 0 || id >= r.NextID || seen[id] {
			return fmt.Errorf("record id %d is missing, repeated or ahead of the file's id counter: the file has been edited by hand or damaged", id)
		}
		seen[id] = true
		return nil
	}
	for _, m := range r.Machines {
		if err := note(m.ID); err != nil {
			return err
		}
	}
	for _, w := range r.Workers {
		if err := note(w.ID); err != nil {
			return err
		}
	}
	for _, b := range r.Badges {
		if err := note(b.ID); err != nil {
			return err
		}
	}
	for _, e := range r.MachineLog {
		if err := note(e.ID); err != nil {
			return err
		}
	}
	for _, v := range r.Vault {
		if err := note(v.ID); err != nil {
			return err
		}
	}
	return r.Settings.Validate()
}

func (r *Register) newID() int {
	id := r.NextID
	r.NextID++
	return id
}

func (r *Register) logChange(now time.Time, format string, args ...any) {
	r.Changes = append(r.Changes, Change{At: now.UTC().Truncate(time.Second), What: fmt.Sprintf(format, args...)})
}

// Key reduces a name, a serial or a badge number to what identifies it, so
// "Room 1" and "room1", "A. Rao" and "a rao", "TLD-0042" and "tld 0042" match.
func Key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// ---------- settings ----------

// PutSettings replaces the settings. A change to any limit clears the
// operator's confirmation, so a relaxed limit cannot silently inherit an
// earlier sign-off, and every changed figure goes into the change log.
func (r *Register) PutSettings(in Settings, now time.Time) error {
	in.Facility = strings.TrimSpace(in.Facility)
	in.RSO = strings.TrimSpace(in.RSO)
	in.ActAndRules = strings.TrimSpace(in.ActAndRules)
	if err := in.Validate(); err != nil {
		return err
	}
	old := r.Settings
	in.LimitsConfirmedOn, in.LimitsConfirmedBy = old.LimitsConfirmedOn, old.LimitsConfirmedBy
	oldNamed, newNamed := old.Limits.named(), in.Limits.named()
	names := make([]string, 0, len(oldNamed))
	for k := range oldNamed {
		names = append(names, k)
	}
	sort.Strings(names)
	changed := false
	for _, k := range names {
		if oldNamed[k] != newNamed[k] {
			changed = true
			r.logChange(now, "Dose limit %q changed from %s mSv to %s mSv; past years are now judged against the new figure", k, oldNamed[k], newNamed[k])
		}
	}
	if changed && !old.LimitsConfirmedOn.Zero() {
		in.LimitsConfirmedOn, in.LimitsConfirmedBy = Date{}, ""
		r.logChange(now, "Limit confirmation cleared because a limit changed")
	}
	if old.BadgeMonths != in.BadgeMonths {
		r.logChange(now, "Badge period changed from %d to %d months (entries already recorded keep their own period)", old.BadgeMonths, in.BadgeMonths)
	}
	if old.QAMonths != in.QAMonths {
		r.logChange(now, "QA interval changed from %d to %d months", old.QAMonths, in.QAMonths)
	}
	if old.ActAndRules != in.ActAndRules {
		r.logChange(now, "Governing Act and rules text changed")
	}
	if old.Facility != in.Facility || old.RSO != in.RSO {
		r.logChange(now, "Facility or RSO name changed")
	}
	r.Settings = in
	return nil
}

// ConfirmLimits records that a named person checked the limits.
func (r *Register) ConfirmLimits(by string, now time.Time) error {
	by = strings.TrimSpace(by)
	if by == "" {
		return errors.New("name the person who checked the limits against the current AERB documents")
	}
	r.Settings.LimitsConfirmedOn = DateOf(now)
	r.Settings.LimitsConfirmedBy = by
	r.logChange(now, "Dose limits confirmed by %s", by)
	return nil
}
