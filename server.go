package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/aerb-elora-radiation-safety-tld/internal/rad"
)

const (
	maxBodyBytes  = 1 << 20  // JSON requests
	maxVaultBytes = 20 << 20 // one filed document
)

// Server is the local web interface and its JSON API over one Store. It makes
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	now   func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/doses", s.handleDoses)
	s.mux.HandleFunc("GET /api/tld-log.csv", s.handleCSV)
	s.mux.HandleFunc("GET /api/vault/file", s.handleVaultFile)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("POST /api/settings/confirm", s.handleConfirm)
	s.mux.HandleFunc("PUT /api/machine", s.handleMachine)
	s.mux.HandleFunc("POST /api/machine/event", s.handleMachineEvent)
	s.mux.HandleFunc("PUT /api/worker", s.handleWorker)
	s.mux.HandleFunc("POST /api/badge", s.handleBadge)
	s.mux.HandleFunc("POST /api/vault", s.handleVaultAdd)
	s.mux.HandleFunc("POST /api/vault/retire", s.handleVaultRetire)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A page from another site open in the same browser must not be able to
	// write to this register: browsers send Origin on cross-site writes.
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("request from another site refused"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) today() rad.Date { return rad.DateOf(s.now()) }

// ---------- reads ----------

type badgeView struct {
	rad.BadgeEntry
	Period       string `json:"period"`
	SupersededBy int    `json:"supersededBy"`
}

type eventView struct {
	rad.MachineEvent
	SupersededBy int `json:"supersededBy"`
}

type machineView struct {
	rad.Machine
	Name string      `json:"name"`
	QA   rad.QAState `json:"qa"`
}

type vaultView struct {
	rad.VaultDoc
	Integrity string `json:"integrity"`
	KindLabel string `json:"kindLabel"`
}

type stateResponse struct {
	Today          rad.Date          `json:"today"`
	DataFile       string            `json:"dataFile"`
	VaultDir       string            `json:"vaultDir"`
	Settings       rad.Settings      `json:"settings"`
	Draft          bool              `json:"draft"`
	Defaults       rad.Settings      `json:"defaults"`
	Sources        map[string]string `json:"sources"`
	EquipmentTypes map[string]string `json:"equipmentTypes"`
	VaultKinds     map[string]string `json:"vaultKinds"`
	CurrentPeriod  rad.Month         `json:"currentPeriod"`
	Machines       []machineView     `json:"machines"`
	Workers        []rad.Worker      `json:"workers"`
	LookAlikes     [][2]int          `json:"lookAlikes"`
	Badges         []badgeView       `json:"badges"`
	MachineLog     []eventView       `json:"machineLog"`
	Vault          []vaultView       `json:"vault"`
	Changes        []rad.Change      `json:"changes"`
	Board          rad.Board         `json:"board"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	out := stateResponse{
		Today: today, DataFile: s.store.Path(), VaultDir: s.store.VaultDir(), Defaults: rad.DefaultSettings(),
		Sources:        map[string]string{"doseLimits": rad.SourceDoseLimits, "qa": rad.SourceQA},
		EquipmentTypes: rad.EquipmentTypes, VaultKinds: rad.VaultKinds,
		Machines: []machineView{}, Badges: []badgeView{}, MachineLog: []eventView{}, Vault: []vaultView{},
	}
	var docs []rad.VaultDoc
	s.store.Read(func(reg *rad.Register) { docs = append(docs, reg.Vault...) })
	integrity := s.store.Integrity(docs)
	s.store.Read(func(reg *rad.Register) {
		out.Settings, out.Draft = reg.Settings, reg.Settings.Draft()
		out.CurrentPeriod = rad.AlignedPeriodStart(today.MonthOf(), reg.Settings.BadgeMonths)
		for _, m := range reg.Machines {
			out.Machines = append(out.Machines, machineView{Machine: m, Name: m.Name(), QA: reg.QA(m)})
		}
		out.Workers = append([]rad.Worker{}, reg.Workers...)
		out.LookAlikes = reg.LookAlikes()
		for _, b := range reg.Badges {
			out.Badges = append(out.Badges, badgeView{BadgeEntry: b, Period: b.PeriodLabel(), SupersededBy: reg.SupersededBy(b.ID)})
		}
		gone := map[int]int{}
		for _, e := range reg.MachineLog {
			if e.Supersedes != 0 {
				gone[e.Supersedes] = e.ID
			}
		}
		for _, e := range reg.MachineLog {
			out.MachineLog = append(out.MachineLog, eventView{MachineEvent: e, SupersededBy: gone[e.ID]})
		}
		for _, v := range reg.Vault {
			out.Vault = append(out.Vault, vaultView{VaultDoc: v, Integrity: integrity[v.ID], KindLabel: rad.VaultKinds[v.Kind]})
		}
		out.Changes = append([]rad.Change{}, reg.Changes...)
		out.Board = reg.BuildBoard(today, integrity)
	})
	writeJSON(w, http.StatusOK, out)
}

type dosesResponse struct {
	Year      int           `json:"year"`
	Draft     bool          `json:"draft"`
	Summaries []rad.Summary `json:"summaries"`
}

func (s *Server) handleDoses(w http.ResponseWriter, r *http.Request) {
	today := s.today()
	year := today.Year
	if raw := strings.TrimSpace(r.URL.Query().Get("year")); raw != "" {
		y, err := strconv.Atoi(raw)
		if err != nil || y < 1990 || y > today.Year {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a year from 1990 to %d", raw, today.Year))
			return
		}
		year = y
	}
	out := dosesResponse{Year: year}
	s.store.Read(func(reg *rad.Register) {
		out.Draft = reg.Settings.Draft()
		out.Summaries = reg.Summaries(year, today)
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The file name carries no worker name or badge number.
	w.Header().Set("Content-Disposition", `attachment; filename="tld-log.csv"`)
	s.store.Read(func(reg *rad.Register) { _ = rad.WriteBadgeCSV(w, reg) })
}

func (s *Server) handleVaultFile(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.URL.Query().Get("id"))
	var doc rad.VaultDoc
	var ok bool
	s.store.Read(func(reg *rad.Register) { doc, ok = reg.VaultDoc(id) })
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Errorf("no vault document #%d", id))
		return
	}
	raw, status := s.store.ReadVaultFile(doc)
	if status != rad.IntegrityOK {
		writeError(w, http.StatusConflict, fmt.Errorf("the stored file for document #%d is %s: restore it from your backup", id, status))
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%d%s"`, doc.Kind, doc.ID, doc.Ext))
	_, _ = w.Write(raw)
}

// ---------- writes ----------

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in rad.Settings
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return nil, reg.PutSettings(in, s.now()) })
}

func (s *Server) handleConfirm(w http.ResponseWriter, r *http.Request) {
	var in struct {
		By string `json:"by"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return nil, reg.ConfirmLimits(in.By, s.now()) })
}

func (s *Server) handleMachine(w http.ResponseWriter, r *http.Request) {
	var in rad.Machine
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return reg.PutMachine(in, s.now()) })
}

func (s *Server) handleMachineEvent(w http.ResponseWriter, r *http.Request) {
	var in rad.MachineEvent
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return reg.AppendMachineEvent(in, s.now()) })
}

func (s *Server) handleWorker(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Worker   rad.Worker `json:"worker"`
		Distinct bool       `json:"distinct"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) {
		saved, notes, err := reg.PutWorker(in.Worker, in.Distinct, s.now())
		if notes == nil {
			notes = []string{}
		}
		return map[string]any{"worker": saved, "notes": notes}, err
	})
}

func (s *Server) handleBadge(w http.ResponseWriter, r *http.Request) {
	var in rad.BadgeEntry
	if !decodeBody(w, r, &in) {
		return
	}
	if in.ID != 0 || !in.RecordedAt.IsZero() {
		writeError(w, http.StatusBadRequest, errors.New("the entry number and recording time are set by the tool, not by the request"))
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return reg.AppendBadge(in, s.now()) })
}

// handleVaultAdd files a document. The details come in the query string and
// the body is the file itself. The details are checked before the file is
// stored, and the file is removed again if the register cannot be saved.
func (s *Server) handleVaultAdd(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	machineID, _ := strconv.Atoi(q.Get("machineId"))
	issued, err := rad.ParseDate(q.Get("issuedOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	expires, err := rad.ParseDate(q.Get("expiresOn"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	doc := rad.VaultDoc{Kind: q.Get("kind"), Title: q.Get("title"), MachineID: machineID, RefNo: q.Get("refNo"),
		IssuedOn: issued, ExpiresOn: expires, Note: q.Get("note"), Ext: strings.ToLower(filepath.Ext(q.Get("filename")))}
	var checkErr error
	s.store.Read(func(reg *rad.Register) { checkErr = reg.CheckVaultDoc(&doc) })
	if checkErr != nil {
		writeError(w, http.StatusBadRequest, checkErr)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxVaultBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("the file could not be read or is over 20 MB: %w", err))
		return
	}
	hash, err := s.store.PutVaultFile(raw, doc.Ext)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	doc.SHA256, doc.Size = hash, int64(len(raw))
	var saved rad.VaultDoc
	if err := s.store.Write(func(reg *rad.Register) error {
		saved, err = reg.AddVaultDoc(doc, s.now())
		return err
	}); err != nil {
		s.store.RemoveVaultFile(hash, doc.Ext)
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleVaultRetire(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID  int    `json:"id"`
		Why string `json:"why"`
	}
	if !decodeBody(w, r, &in) {
		return
	}
	s.write(w, func(reg *rad.Register) (any, error) { return nil, reg.RetireVaultDoc(in.ID, in.Why, s.now()) })
}

// ---------- plumbing ----------

func (s *Server) write(w http.ResponseWriter, fn func(reg *rad.Register) (any, error)) {
	var out any
	err := s.store.Write(func(reg *rad.Register) error {
		var err error
		out, err = fn(reg)
		return err
	})
	if err != nil {
		var la *rad.LookAlikeError
		if errors.As(err, &la) {
			writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "lookAlike": la.Other.ID})
			return
		}
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if out == nil {
		out = map[string]bool{"ok": true}
	}
	writeJSON(w, http.StatusOK, out)
}

func decodeBody(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("could not read the request: %w", err))
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
