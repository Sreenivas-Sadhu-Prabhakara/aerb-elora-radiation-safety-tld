package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/aerb-elora-radiation-safety-tld/internal/rad"
)

var testNow = time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

func newTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test-data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, fstest.MapFS{"index.html": {Data: []byte("ui")}})
	s.now = func() time.Time { return testNow }
	return s, path
}

func call(t *testing.T, s *Server, method, url, body string, headers ...string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, url, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestEmptyRegisterIsNotAllClear(t *testing.T) {
	s, _ := newTestServer(t)
	code, out := call(t, s, "GET", "/api/state", "")
	if code != 200 {
		t.Fatal(code)
	}
	board := out["board"].(map[string]any)
	if board["empty"] != true || out["draft"] != true {
		t.Errorf("empty register: %v draft %v", board["empty"], out["draft"])
	}
}

func TestDoseWithCommaIsRefusedAtTheAPI(t *testing.T) {
	s, _ := newTestServer(t)
	code, out := call(t, s, "PUT", "/api/worker", `{"worker":{"name":"Asha Rao","badgeNo":"T1","category":"worker","startMonth":"2026-01"},"distinct":false}`)
	if code != 200 {
		t.Fatal(out)
	}
	id := out["worker"].(map[string]any)["id"].(float64)
	body := `{"kind":"dose","workerId":` + jsonNum(id) + `,"periodStart":"2026-07","result":"reported","wholeBody":"1,5"}`
	code, out = call(t, s, "POST", "/api/badge", body)
	if code != 400 || !strings.Contains(out["error"].(string), `"1,5" has a comma`) {
		t.Errorf("comma dose: %d %v", code, out)
	}
	body = strings.Replace(body, `"1,5"`, `"1.5"`, 1)
	if code, out = call(t, s, "POST", "/api/badge", body); code != 200 || out["wholeBody"] != "1.50" {
		t.Errorf("good dose: %d %v", code, out)
	}
	if code, _ = call(t, s, "POST", "/api/badge", `{"id":99,"kind":"dose","workerId":1,"periodStart":"2026-04","result":"bdl","wholeBody":"0"}`); code != 400 {
		t.Error("a request choosing its own entry id was accepted")
	}
	code, out = call(t, s, "PUT", "/api/worker", `{"worker":{"name":"asha rao","category":"worker","startMonth":"2026-01"},"distinct":false}`)
	if code != 409 || out["lookAlike"] == nil {
		t.Errorf("look-alike: %d %v", code, out)
	}
	code, _ = call(t, s, "GET", "/api/doses?year=2026", "")
	if code != 200 {
		t.Error("doses")
	}
	if code, _ = call(t, s, "GET", "/api/doses?year=2027", ""); code != 400 {
		t.Error("a future year was accepted")
	}
}

func jsonNum(f float64) string { b, _ := json.Marshal(f); return string(b) }

func TestCrossSiteWriteRefused(t *testing.T) {
	s, _ := newTestServer(t)
	code, _ := call(t, s, "PUT", "/api/machine", `{"room":"R","type":"ct"}`, "Origin", "https://evil.example")
	if code != 403 {
		t.Errorf("cross-site write: %d", code)
	}
	code, _ = call(t, s, "PUT", "/api/machine", `{"room":"R","type":"ct"}`, "Origin", "http://example.com")
	if code != 200 { // httptest's Host is example.com: same origin
		t.Errorf("same-origin write: %d", code)
	}
}

func TestVaultFileIntegrity(t *testing.T) {
	s, path := newTestServer(t)
	code, out := call(t, s, "POST", "/api/vault?kind=rso-certificate&title=RSO+level+1&filename=cert.pdf&expiresOn=2030-01-01", "%PDF-1.4 fake")
	if code != 200 {
		t.Fatal(out)
	}
	hash := out["sha256"].(string)
	stored := filepath.Join(strings.TrimSuffix(path, ".json")+"-vault", hash+".pdf")
	if info, err := os.Stat(stored); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("stored file: %v %v", err, info)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/vault/file?id=1", nil))
	if rec.Code != 200 || rec.Body.String() != "%PDF-1.4 fake" || !strings.Contains(rec.Header().Get("Content-Disposition"), "rso-certificate-1.pdf") {
		t.Fatalf("download: %d %q", rec.Code, rec.Header().Get("Content-Disposition"))
	}
	os.WriteFile(stored, []byte("%PDF-1.4 changed"), 0o600)
	_, st := call(t, s, "GET", "/api/state", "")
	if v := st["vault"].([]any)[0].(map[string]any); v["integrity"] != rad.IntegrityAltered {
		t.Errorf("altered file reads %v", v["integrity"])
	}
	rec = httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/vault/file?id=1", nil))
	if rec.Code != 409 {
		t.Errorf("altered file served: %d", rec.Code)
	}
	os.Remove(stored)
	_, st = call(t, s, "GET", "/api/state", "")
	if v := st["vault"].([]any)[0].(map[string]any); v["integrity"] != rad.IntegrityMissing {
		t.Errorf("deleted file reads %v", v["integrity"])
	}
	if code, _ := call(t, s, "POST", "/api/vault?kind=other&title=x&filename=a.exe", "MZ"); code != 400 {
		t.Error("exe accepted")
	}
	if code, _ := call(t, s, "POST", "/api/vault?kind=other&title=x&filename=a.pdf", ""); code != 400 {
		t.Error("empty file accepted")
	}
}

func TestCSVExport(t *testing.T) {
	s, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/tld-log.csv", nil))
	if rec.Code != 200 || !strings.HasPrefix(rec.Body.String(), "entry,recorded_at_utc") {
		t.Errorf("csv: %d %s", rec.Code, rec.Body.String())
	}
}

// ---------- the store ----------

func TestStoreRefusesDamagedFiles(t *testing.T) {
	dir := t.TempDir()
	good := rad.New()
	raw, _ := json.Marshal(good)
	cases := map[string]string{
		"empty":     "",
		"blank":     "  \n",
		"truncated": string(raw[:len(raw)/2]),
		"foreign":   `{"permits":[]}`,
		"untagged":  `{"settings":{}}`,
		"notjson":   "hello",
	}
	for name, body := range cases {
		p := filepath.Join(dir, name+".json")
		os.WriteFile(p, []byte(body), 0o600)
		if _, err := OpenStore(p); err == nil {
			t.Errorf("%s file opened", name)
		}
		if after, _ := os.ReadFile(p); string(after) != body {
			t.Errorf("%s file was changed", name)
		}
	}
}

func TestStoreSurvivesRestartAndFailedWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.json")
	st, _ := OpenStore(p)
	if err := st.Write(func(r *rad.Register) error {
		_, err := r.PutMachine(rad.Machine{Room: "Room 1", Type: "ct", Serial: "S1"}, testNow)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if err := st.Write(func(r *rad.Register) error {
		r.Machines = nil
		return boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	st.Read(func(r *rad.Register) {
		if len(r.Machines) != 1 {
			t.Error("a failed write changed memory")
		}
	})
	again, err := OpenStore(p)
	if err != nil {
		t.Fatal(err)
	}
	again.Read(func(r *rad.Register) {
		if len(r.Machines) != 1 || r.Machines[0].Serial != "S1" || len(r.Changes) != 1 {
			t.Errorf("after restart: %+v", r)
		}
	})
	info, _ := os.Stat(p)
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode %v", info.Mode().Perm())
	}
}

func TestEmbeddedUIServes(t *testing.T) {
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Stat(ui, "index.html"); err != nil {
		t.Fatal(err)
	}
}
