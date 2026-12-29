package rad

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// EquipmentTypes are the kinds of diagnostic X-ray unit AERB's e-LORA licence
// covers, as named on AERB's medical X-ray page. "other" is for anything else.
var EquipmentTypes = map[string]string{
	"radiography":  "Radiography (fixed or mobile)",
	"fluoroscopy":  "Fluoroscopy / C-arm / interventional",
	"ct":           "Computed tomography (CT)",
	"mammography":  "Mammography",
	"dental-intra": "Dental intra-oral",
	"dental-opg":   "Dental OPG / CBCT",
	"bmd":          "Bone mineral densitometer",
	"other":        "Other",
}

// Machine is one X-ray unit and its e-LORA registration or licence.
//
// The licence expiry is whatever is printed on the licence. This tool does not
// work it out from the issue date: how long an AERB licence stays valid was not
// settled when the tool was written, and a guessed validity would put a wrong
// date on the board.
type Machine struct {
	ID             int    `json:"id"`
	Room           string `json:"room"`
	Type           string `json:"type"`
	Make           string `json:"make"`
	Model          string `json:"model"`
	Serial         string `json:"serial"`
	LicenceNo      string `json:"licenceNo"`
	LicenceIssued  Date   `json:"licenceIssued"`
	LicenceExpires Date   `json:"licenceExpires"`
	// QAMonths overrides the facility QA interval for this unit; 0 = use it.
	QAMonths  int    `json:"qaMonths"`
	Retired   bool   `json:"retired"`
	RetiredOn Date   `json:"retiredOn"`
	Note      string `json:"note"`
}

// Name is how the unit is shown: room, type and serial.
func (m Machine) Name() string {
	label := EquipmentTypes[m.Type]
	if label == "" {
		label = m.Type
	}
	s := strings.TrimSpace(m.Room + " · " + label)
	if m.Serial != "" {
		s += " · S/N " + m.Serial
	}
	return s
}

// Machine finds a unit by id.
func (r *Register) Machine(id int) (Machine, bool) {
	for _, m := range r.Machines {
		if m.ID == id {
			return m, true
		}
	}
	return Machine{}, false
}

// PutMachine adds a unit (ID 0) or edits one. Two units with the same serial
// number once case, spaces and punctuation are removed are refused: they would
// be one machine on two rows, each with half its history.
func (r *Register) PutMachine(in Machine, now time.Time) (Machine, error) {
	in.Room = strings.TrimSpace(in.Room)
	in.Make = strings.TrimSpace(in.Make)
	in.Model = strings.TrimSpace(in.Model)
	in.Serial = strings.TrimSpace(in.Serial)
	in.LicenceNo = strings.TrimSpace(in.LicenceNo)
	in.Note = strings.TrimSpace(in.Note)
	if in.Room == "" {
		return Machine{}, errors.New("name the room or location of the unit")
	}
	if _, ok := EquipmentTypes[in.Type]; !ok {
		return Machine{}, fmt.Errorf("%q is not an equipment type this tool knows: choose one from the list", in.Type)
	}
	if in.QAMonths < 0 || in.QAMonths > 120 {
		return Machine{}, fmt.Errorf("a QA interval of %d months is outside 0 to 120", in.QAMonths)
	}
	if !in.LicenceIssued.Zero() && !in.LicenceExpires.Zero() && in.LicenceExpires.Before(in.LicenceIssued) {
		return Machine{}, fmt.Errorf("the licence expires on %s, before it was issued on %s", in.LicenceExpires, in.LicenceIssued)
	}
	if in.Retired && in.RetiredOn.Zero() {
		in.RetiredOn = DateOf(now)
	}
	if !in.Retired {
		in.RetiredOn = Date{}
	}
	if k := Key(in.Serial); k != "" {
		for _, m := range r.Machines {
			if m.ID != in.ID && Key(m.Serial) == k {
				return Machine{}, fmt.Errorf("serial number %q is already on the register as %s", in.Serial, m.Name())
			}
		}
	}
	if in.ID == 0 {
		in.ID = r.newID()
		r.Machines = append(r.Machines, in)
		r.logChange(now, "Machine #%d added: %s", in.ID, in.Name())
		return in, nil
	}
	for i, m := range r.Machines {
		if m.ID == in.ID {
			r.Machines[i] = in
			r.logChange(now, "Machine #%d edited: %s", in.ID, describeMachineChange(m, in))
			return in, nil
		}
	}
	return Machine{}, fmt.Errorf("no machine #%d on the register", in.ID)
}

func describeMachineChange(a, b Machine) string {
	var parts []string
	add := func(name, x, y string) {
		if x != y {
			parts = append(parts, fmt.Sprintf("%s %q → %q", name, x, y))
		}
	}
	add("room", a.Room, b.Room)
	add("type", a.Type, b.Type)
	add("make", a.Make, b.Make)
	add("model", a.Model, b.Model)
	add("serial", a.Serial, b.Serial)
	add("licence no.", a.LicenceNo, b.LicenceNo)
	add("licence issued", a.LicenceIssued.String(), b.LicenceIssued.String())
	add("licence expires", a.LicenceExpires.String(), b.LicenceExpires.String())
	add("QA months", fmt.Sprint(a.QAMonths), fmt.Sprint(b.QAMonths))
	add("retired", fmt.Sprint(a.Retired), fmt.Sprint(b.Retired))
	add("note", a.Note, b.Note)
	if len(parts) == 0 {
		return "no change"
	}
	return strings.Join(parts, "; ")
}

// ---------- the QA and repair log ----------

// Machine event kinds.
const (
	EventQA     = "qa"
	EventRepair = "repair"
	EventVoid   = "void" // a correction that cancels the entry it supersedes
)

// MachineEvent is one line of a unit's append-only QA and repair log.
// RecordedAt is the machine clock when it was entered; Date is the day the
// user says the test or repair happened. They are separate on purpose.
type MachineEvent struct {
	ID         int       `json:"id"`
	RecordedAt time.Time `json:"recordedAt"`
	MachineID  int       `json:"machineId"`
	Kind       string    `json:"kind"`
	Date       Date      `json:"date"`
	Result     string    `json:"result"` // "pass" or "fail" for a QA test
	Agency     string    `json:"agency"`
	ReportRef  string    `json:"reportRef"`
	Note       string    `json:"note"`
	Supersedes int       `json:"supersedes"`
	Reason     string    `json:"reason"`
}

// supersededEvents is the set of machine-log ids replaced by a later entry.
func (r *Register) supersededEvents() map[int]int {
	out := map[int]int{}
	for _, e := range r.MachineLog {
		if e.Supersedes != 0 {
			out[e.Supersedes] = e.ID
		}
	}
	return out
}

// EffectiveEvents are the machine-log entries still in force: not superseded
// and not a void. The order of the log does not matter.
func (r *Register) EffectiveEvents(machineID int) []MachineEvent {
	gone := r.supersededEvents()
	var out []MachineEvent
	for _, e := range r.MachineLog {
		if e.MachineID == machineID && e.Kind != EventVoid && gone[e.ID] == 0 {
			out = append(out, e)
		}
	}
	return out
}

// AppendMachineEvent records a QA test or a repair, or (with Supersedes set) a
// correction of an earlier one. The date may not be in the future.
func (r *Register) AppendMachineEvent(in MachineEvent, now time.Time) (MachineEvent, error) {
	in.Agency = strings.TrimSpace(in.Agency)
	in.ReportRef = strings.TrimSpace(in.ReportRef)
	in.Note = strings.TrimSpace(in.Note)
	in.Reason = strings.TrimSpace(in.Reason)
	today := DateOf(now)
	if in.Supersedes != 0 {
		gone := r.supersededEvents()
		var old *MachineEvent
		for i := range r.MachineLog {
			if r.MachineLog[i].ID == in.Supersedes {
				old = &r.MachineLog[i]
			}
		}
		if old == nil || old.Kind == EventVoid {
			return MachineEvent{}, fmt.Errorf("there is no entry #%d to correct", in.Supersedes)
		}
		if gone[old.ID] != 0 {
			return MachineEvent{}, fmt.Errorf("entry #%d was already corrected by #%d: correct that one instead", old.ID, gone[old.ID])
		}
		if in.Reason == "" {
			return MachineEvent{}, errors.New("a correction needs a reason")
		}
		in.MachineID = old.MachineID
		if in.Kind == EventVoid {
			in.Date, in.Result = Date{}, ""
		}
	} else if in.Kind == EventVoid {
		return MachineEvent{}, errors.New("a void must name the entry it cancels")
	}
	if _, ok := r.Machine(in.MachineID); !ok {
		return MachineEvent{}, fmt.Errorf("no machine #%d on the register", in.MachineID)
	}
	switch in.Kind {
	case EventQA:
		if in.Result != "pass" && in.Result != "fail" {
			return MachineEvent{}, errors.New("say whether the QA test passed or failed")
		}
	case EventRepair:
		in.Result = ""
	case EventVoid:
	default:
		return MachineEvent{}, fmt.Errorf("%q is not a QA test or a repair", in.Kind)
	}
	if in.Kind != EventVoid {
		if in.Date.Zero() {
			return MachineEvent{}, errors.New("give the date of the test or repair")
		}
		if in.Date.After(today) {
			return MachineEvent{}, fmt.Errorf("%s is in the future: record a test or repair once it has happened", in.Date)
		}
	}
	in.ID = r.newID()
	in.RecordedAt = now.UTC().Truncate(time.Second)
	r.MachineLog = append(r.MachineLog, in)
	return in, nil
}

// QAState is where a unit stands on QA.
type QAState struct {
	LastQA     Date   `json:"lastQa"`
	LastResult string `json:"lastResult"`
	LastRepair Date   `json:"lastRepair"`
	Months     int    `json:"months"`
	// Due is the date the next QA test is due. It is the zero date when there
	// is no QA on record; DueNow is set when the unit needs a test regardless
	// of the interval (failed last test, or repaired since).
	Due    Date   `json:"due"`
	DueNow bool   `json:"dueNow"`
	Why    string `json:"why"`
}

// QA works out a unit's QA position from its effective log. A repair dated
// after the last QA test makes a test due at once; a test on the same day as a
// repair is taken to follow it.
func (r *Register) QA(m Machine) QAState {
	months := m.QAMonths
	if months == 0 {
		months = r.Settings.QAMonths
	}
	st := QAState{Months: months}
	var lastQA MachineEvent
	for _, e := range r.EffectiveEvents(m.ID) {
		switch e.Kind {
		case EventQA:
			if lastQA.ID == 0 || e.Date.After(lastQA.Date) || (e.Date == lastQA.Date && e.Result == "fail") {
				lastQA = e
			}
		case EventRepair:
			if e.Date.After(st.LastRepair) {
				st.LastRepair = e.Date
			}
		}
	}
	st.LastQA, st.LastResult = lastQA.Date, lastQA.Result
	switch {
	case lastQA.ID == 0:
		st.DueNow = true
		st.Why = "No QA test on record for this unit"
	case lastQA.Result == "fail":
		st.DueNow = true
		st.Why = fmt.Sprintf("The last QA test, on %s, failed", lastQA.Date)
	case st.LastRepair.After(lastQA.Date):
		st.DueNow = true
		st.Why = fmt.Sprintf("Repaired on %s, after the last QA test on %s: QA is needed after a repair", st.LastRepair, lastQA.Date)
	default:
		st.Due = lastQA.Date.AddMonths(months)
		st.Why = fmt.Sprintf("Last QA %s passed; at least every %d months", lastQA.Date, months)
	}
	return st
}
