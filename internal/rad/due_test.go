package rad

import (
	"bytes"
	"strings"
	"testing"
)

func addMachine(t *testing.T, r *Register, m Machine) Machine {
	t.Helper()
	if m.Type == "" {
		m.Type = "radiography"
	}
	if m.Room == "" {
		m.Room = "Room 1"
	}
	out, err := r.PutMachine(m, now)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func qa(t *testing.T, r *Register, m Machine, date, result string) MachineEvent {
	t.Helper()
	e, err := r.AppendMachineEvent(MachineEvent{MachineID: m.ID, Kind: EventQA, Date: MustDate(date), Result: result}, now)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func itemsFor(b Board, area string) []BoardItem {
	var out []BoardItem
	for _, it := range b.Items {
		if it.Area == area {
			out = append(out, it)
		}
	}
	return out
}

func TestLevelTiers(t *testing.T) {
	d := MustDate("2026-12-29")
	cases := map[string]string{
		"2026-12-28": LevelOverdue, "2026-12-29": Level30, "2027-01-28": Level30, "2027-01-29": Level60,
		"2027-02-27": Level60, "2027-02-28": Level90, "2027-03-29": Level90, "2027-03-30": LevelOK,
	}
	for due, want := range cases {
		if got, _ := LevelFor(MustDate(due), d); got != want {
			t.Errorf("due %s on %s: %s, want %s", due, d, got, want)
		}
	}
	if got, _ := LevelFor(Date{}, d); got != LevelNoDate {
		t.Error("no date must not read as fine")
	}
}

// Hazard 4: nothing recorded must surface, never be skipped.
func TestBoardSurfacesMissingDates(t *testing.T) {
	r := New()
	b := r.BuildBoard(today(), nil)
	if !b.Empty || len(b.Items) != 0 {
		t.Fatal("an empty register must be reported as empty")
	}
	addMachine(t, r, Machine{Serial: "A1"})
	b = r.BuildBoard(today(), nil)
	if b.Empty {
		t.Fatal("register with a machine reads empty")
	}
	lic := itemsFor(b, "licence")
	if len(lic) != 1 || lic[0].Level != LevelNoDate {
		t.Errorf("no licence expiry: %+v", lic)
	}
	q := itemsFor(b, "qa")
	if len(q) != 1 || q[0].Level != LevelOverdue || !strings.Contains(q[0].What, "No QA test on record") {
		t.Errorf("no QA ever: %+v", q)
	}
}

func TestLicenceExpiry(t *testing.T) {
	r := New()
	addMachine(t, r, Machine{Serial: "A1", LicenceNo: "L-1", LicenceExpires: MustDate("2026-12-28")})
	addMachine(t, r, Machine{Room: "Room 2", Serial: "A2", LicenceNo: "L-2", LicenceExpires: MustDate("2027-02-15")})
	lic := itemsFor(r.BuildBoard(today(), nil), "licence")
	if lic[0].Level != LevelOverdue || !strings.Contains(lic[0].What, "EXPIRED") || lic[0].DaysLeft != -1 {
		t.Errorf("expired licence: %+v", lic[0])
	}
	if lic[1].Level != Level60 || lic[1].DaysLeft != 48 {
		t.Errorf("licence in 48 days: %+v", lic[1])
	}
}

func TestQAScheduleAndRepair(t *testing.T) {
	r := New()
	m := addMachine(t, r, Machine{Serial: "A1"})
	qa(t, r, m, "2024-02-29", "pass")
	st := r.QA(m)
	if st.DueNow || st.Due.String() != "2026-02-28" {
		t.Fatalf("QA due %s (now %v)", st.Due, st.DueNow)
	}
	if lv, _ := LevelFor(st.Due, today()); lv != LevelOverdue {
		t.Error("QA two years old is not overdue")
	}
	qa(t, r, m, "2026-06-10", "pass")
	if r.QA(m).Due.String() != "2028-06-10" {
		t.Errorf("next due %s", r.QA(m).Due)
	}
	// A repair after the last QA makes QA due now.
	if _, err := r.AppendMachineEvent(MachineEvent{MachineID: m.ID, Kind: EventRepair, Date: MustDate("2026-11-02"), Note: "tube replaced"}, now); err != nil {
		t.Fatal(err)
	}
	st = r.QA(m)
	if !st.DueNow || !strings.Contains(st.Why, "Repaired on 2026-11-02") {
		t.Errorf("repair did not bring QA due: %+v", st)
	}
	f := qa(t, r, m, "2026-11-20", "fail")
	if st = r.QA(m); !st.DueNow || !strings.Contains(st.Why, "failed") {
		t.Errorf("failed QA: %+v", st)
	}
	// A wrongly-entered failure is corrected by a new entry, not an edit.
	if _, err := r.AppendMachineEvent(MachineEvent{Kind: EventQA, Supersedes: f.ID, Reason: "result typed wrong", Date: MustDate("2026-11-20"), Result: "pass"}, now); err != nil {
		t.Fatal(err)
	}
	if st = r.QA(m); st.DueNow || st.Due.String() != "2028-11-20" {
		t.Errorf("after correction: %+v", st)
	}
	if len(r.MachineLog) != 5 {
		t.Error("the corrected entry was removed from the log")
	}
	// A unit's own interval overrides the facility's.
	m.QAMonths = 12
	r.PutMachine(m, now)
	if r.QA(m).Due.String() != "2027-11-20" {
		t.Errorf("override: %s", r.QA(m).Due)
	}
	if _, err := r.AppendMachineEvent(MachineEvent{MachineID: m.ID, Kind: EventQA, Date: MustDate("2026-12-30"), Result: "pass"}, now); err == nil {
		t.Error("a future QA date was accepted")
	}
}

func TestDuplicateSerialRefused(t *testing.T) {
	r := New()
	addMachine(t, r, Machine{Serial: "SN-001"})
	if _, err := r.PutMachine(Machine{Room: "Room 2", Type: "ct", Serial: "sn 001"}, now); err == nil {
		t.Error("the same serial typed differently was accepted as a second machine")
	}
	if _, err := r.PutMachine(Machine{Room: "Room 2", Type: "laser"}, now); err == nil {
		t.Error("an unknown equipment type was accepted")
	}
}

func TestRetiredMachineLeavesBoard(t *testing.T) {
	r := New()
	m := addMachine(t, r, Machine{Serial: "A1"})
	m.Retired = true
	r.PutMachine(m, now)
	if len(itemsFor(r.BuildBoard(today(), nil), "qa")) != 0 {
		t.Error("retired unit still on the QA board")
	}
}

func TestBadgeBoard(t *testing.T) {
	r := New()
	w := addWorker(t, r, "Asha Rao", "T-1", CategoryWorker, "2026-01")
	r.AppendBadge(BadgeEntry{Kind: BadgeIssued, WorkerID: w.ID, PeriodStart: mustMonth("2026-07"), Date: MustDate("2026-07-01")}, now)
	dose(t, r, w, "2026-01", "0.1")
	b := r.BuildBoard(today(), nil)
	var whats []string
	for _, it := range b.Items {
		whats = append(whats, it.Level+": "+it.What)
	}
	all := strings.Join(whats, "\n")
	for _, want := range []string{
		"overdue: No badge recorded as issued for the current period starting 2026-10",
		"overdue: Badge not recorded as sent back for the period(s) starting 2026-07",
		"overdue: No dose on record for 2026-04 to 2026-09",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("board lacks %q:\n%s", want, all)
		}
	}
}

func TestDoseOverLimitOnBoard(t *testing.T) {
	r := New()
	w := addWorker(t, r, "A", "1", CategoryTrainee, "2026-01")
	dose(t, r, w, "2026-01", "7")
	found := false
	for _, it := range itemsFor(r.BuildBoard(today(), nil), "dose") {
		found = found || (it.Level == LevelOverdue && strings.Contains(it.What, "OVER THE LIMIT"))
	}
	if !found {
		t.Error("a trainee at 7 mSv is not on the board")
	}
}

// Hazard 6: a vault file deleted or changed on disk is reported, loudly.
func TestVaultIntegrityAndGaps(t *testing.T) {
	r := New()
	m := addMachine(t, r, Machine{Serial: "A1"})
	gaps := r.VaultGaps()
	if len(gaps) != 3 {
		t.Fatalf("gaps %v", gaps)
	}
	doc, err := r.AddVaultDoc(VaultDoc{Kind: "layout-approval", Title: "Layout", MachineID: m.ID, Ext: ".PDF", SHA256: strings.Repeat("a", 64), Size: 10, ExpiresOn: MustDate("2027-01-10")}, now)
	if err != nil {
		t.Fatal(err)
	}
	if doc.StoredName() != strings.Repeat("a", 64)+".pdf" {
		t.Errorf("stored name %s", doc.StoredName())
	}
	if len(r.VaultGaps()) != 2 {
		t.Error("filed layout approval still a gap")
	}
	b := r.BuildBoard(today(), map[int]string{doc.ID: IntegrityAltered})
	got := ""
	for _, it := range itemsFor(b, "vault") {
		got += it.Level + " " + it.What + "\n"
	}
	if !strings.Contains(got, "overdue The stored file is ALTERED") || !strings.Contains(got, "d30 Document expires") {
		t.Errorf("vault board:\n%s", got)
	}
	if _, err := r.AddVaultDoc(VaultDoc{Kind: "rso-certificate", Title: "x", Ext: ".exe", SHA256: strings.Repeat("b", 64), Size: 1}, now); err == nil {
		t.Error("an .exe was filed")
	}
	if err := r.RetireVaultDoc(doc.ID, "", now); err == nil {
		t.Error("retired without a reason")
	}
	if err := r.RetireVaultDoc(doc.ID, "renewed", now); err != nil {
		t.Fatal(err)
	}
	if len(r.Vault) != 1 || len(r.VaultGaps()) != 3 {
		t.Error("retiring removed the record, or the gap did not come back")
	}
}

func TestBadgeCSV(t *testing.T) {
	r := New()
	w := addWorker(t, r, "=HYPERLINK(1)", "T-1", CategoryWorker, "2026-01")
	e := dose(t, r, w, "2026-01", "0.25")
	r.AppendBadge(BadgeEntry{Kind: BadgeDose, Supersedes: e.ID, Reason: "typo", Result: ResultReported, WholeBody: *dp("0.20")}, now)
	r.AppendBadge(BadgeEntry{Kind: BadgeDose, WorkerID: w.ID, PeriodStart: mustMonth("2026-04"), Result: ResultLost}, now)
	var buf bytes.Buffer
	if err := WriteBadgeCSV(&buf, r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 4 {
		t.Fatalf("lines: %d\n%s", len(lines), out)
	}
	if !strings.Contains(lines[1], "'=HYPERLINK(1)") {
		t.Error("formula not neutralised")
	}
	if !strings.Contains(lines[1], ",0.25,") || !strings.HasSuffix(strings.Split(lines[1], ",typo")[0], "") {
		t.Error("original dose missing")
	}
	if !strings.Contains(lines[1], ",3,") || !strings.Contains(lines[2], ",2,,typo") {
		t.Errorf("supersession not shown:\n%s", out)
	}
	if strings.Contains(lines[3], "0.00") {
		t.Errorf("a lost badge exported as a 0 dose: %s", lines[3])
	}
}
