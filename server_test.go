package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/patient-recall-follow-up-scheduler/internal/recall"
)

type harness struct {
	t    *testing.T
	srv  *Server
	now  time.Time
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, _ := fs.Sub(webFiles, "web")
	h := &harness{t: t, srv: NewServer(store, ui), now: time.Date(2027, 1, 10, 10, 0, 0, 0, time.Local), path: path}
	h.srv.clock = func() time.Time { return h.now }
	return h
}

func (h *harness) do(method, path string, body any, into any) int {
	h.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1:20259"+path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if into != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			h.t.Fatalf("%s %s: %v\n%s", method, path, err, rec.Body.String())
		}
	}
	return rec.Code
}

func (h *harness) ok(method, path string, body any, into any) {
	h.t.Helper()
	var raw json.RawMessage
	if code := h.do(method, path, body, &raw); code != 200 {
		h.t.Fatalf("%s %s = %d: %s", method, path, code, raw)
	}
	if into != nil {
		json.Unmarshal(raw, into)
	}
}

func (h *harness) seed() (patientID, recallID string) {
	h.ok("PUT", "/api/settings", recall.Settings{ClinicName: "Sunrise Clinic", ClinicPhone: "080 1234 5678", Market: recall.India, UpcomingDays: 14}, nil)
	var p recall.Patient
	h.ok("POST", "/api/patient", recall.PatientInput{Name: "Asha Rao", Phone: "98450 12345"}, &p)
	h.ok("POST", "/api/consent", map[string]any{"patientId": p.ID, "action": "grant", "channels": []string{"whatsapp"},
		"on": "2027-01-10", "noticeOn": "2027-01-10", "givenBy": "patient", "how": "signed slip"}, nil)
	var r struct{ Recall recall.Recall }
	h.ok("POST", "/api/recall", map[string]any{"patientId": p.ID, "kind": "followup", "reason": "BP review", "dueOn": "2027-01-12"}, &r)
	return p.ID, r.Recall.ID
}

func TestTheWholeDayThroughTheAPI(t *testing.T) {
	h := newHarness(t)
	_, rid := h.seed()
	var b recall.Board
	h.ok("GET", "/api/board", nil, &b)
	if len(b.Upcoming) != 1 || len(b.DueToday) != 0 {
		t.Fatalf("on the 10th: %+v", b)
	}
	h.now = h.now.AddDate(0, 0, 2) // the 12th: the clock moves, no restart
	h.ok("GET", "/api/board", nil, &b)
	if len(b.DueToday) != 1 || b.Today.String() != "2027-01-12" {
		t.Fatalf("on the 12th: today %s, due %d", b.Today, len(b.DueToday))
	}
	var prep recall.Prepared
	h.ok("POST", "/api/recall/event", map[string]any{"recallId": rid, "type": "prepared", "channel": "whatsapp"}, &prep)
	if !strings.Contains(prep.Link, "is%20due%20today%2C%20Tue%2012%20Jan%202027") || strings.Contains(prep.Link, "BP") {
		t.Fatalf("link %s", prep.Link)
	}
	h.ok("POST", "/api/recall/event", map[string]any{"recallId": rid, "type": "sent", "channel": "whatsapp"}, nil)
	h.now = h.now.AddDate(0, 0, 1)
	h.ok("GET", "/api/board", nil, &b)
	if len(b.Missed) != 1 || b.Missed[0].State.Sent == nil || b.Missed[0].Days != 1 {
		t.Fatalf("on the 13th the patient who did not come must be missed: %+v", b.Missed)
	}
	h.ok("POST", "/api/recall/event", map[string]any{"recallId": rid, "type": "attended", "on": "2027-01-13"}, nil)
	h.ok("GET", "/api/board", nil, &b)
	if len(b.Missed) != 0 || b.Counts.Attended != 1 {
		t.Fatalf("after the visit: %+v", b.Counts)
	}
	// Restart: everything is still there.
	store, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	store.Read(func(r *recall.Register) {
		if len(r.Recalls) != 1 || len(r.Recalls[0].Events) != 3 {
			t.Fatalf("after restart: %+v", r.Recalls)
		}
	})
	if info, _ := os.Stat(h.path); info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
}

func TestLookalikeIsAConflictUntilConfirmed(t *testing.T) {
	h := newHarness(t)
	h.seed()
	var out map[string]any
	if code := h.do("POST", "/api/patient", recall.PatientInput{Name: "ASHA RAO", Phone: "7000000000"}, &out); code != http.StatusConflict || out["lookalikes"] == nil {
		t.Fatalf("duplicate = %d %v", code, out)
	}
	h.ok("POST", "/api/patient", recall.PatientInput{Name: "ASHA RAO", Phone: "7000000000", AddAnyway: true}, nil)
}

func TestCrossSiteWritesAndFormPostsAreRefused(t *testing.T) {
	h := newHarness(t)
	req := httptest.NewRequest("POST", "http://127.0.0.1:20259/api/patient", strings.NewReader(`{"name":"X"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site write = %d", rec.Code)
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:20259/api/patient", strings.NewReader(`name=X`))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("form post = %d", rec.Code)
	}
}

func TestEraseNeedsTheNameAndRemovesEverything(t *testing.T) {
	h := newHarness(t)
	pid, _ := h.seed()
	if code := h.do("POST", "/api/patient/erase", map[string]string{"id": pid, "confirmName": "Ravi"}, nil); code != 400 {
		t.Fatalf("erase with the wrong name = %d", code)
	}
	h.ok("POST", "/api/patient/erase", map[string]string{"id": pid, "confirmName": "asha rao"}, nil)
	raw, _ := os.ReadFile(h.path)
	if bytes.Contains(raw, []byte("Asha")) || bytes.Contains(raw, []byte("98450")) || bytes.Contains(raw, []byte("BP review")) {
		t.Fatalf("erased data still in the file:\n%s", raw)
	}
}

func TestMarketChangeRefusedWhileLocalNumbersExist(t *testing.T) {
	h := newHarness(t)
	h.seed()
	// 98450 12345 is a valid Indian mobile and would also read as a valid
	// Philippine one (+63 984...), so switching must be refused.
	if code := h.do("PUT", "/api/settings", recall.Settings{ClinicName: "Sunrise Clinic", Market: recall.Philippines, UpcomingDays: 14}, nil); code != 400 {
		t.Fatalf("market switch with local numbers = %d", code)
	}
}

func TestMissedCSVHasAFixedName(t *testing.T) {
	h := newHarness(t)
	h.seed()
	h.now = h.now.AddDate(0, 0, 5)
	req := httptest.NewRequest("GET", "http://127.0.0.1:20259/api/missed.csv", nil)
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if cd := rec.Header().Get("Content-Disposition"); cd != `attachment; filename="missed-recalls.csv"` {
		t.Fatalf("filename %q", cd)
	}
	if !strings.Contains(rec.Body.String(), "Asha Rao") || strings.Contains(rec.Body.String(), "BP review") {
		t.Fatalf("csv %s", rec.Body.String())
	}
}

func TestDamagedDataFilesAreRefused(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{"empty.json": "", "cut.json": `{"version":1,"patients":[{"id":"p1","na`, "other.json": `{"hello":1}`} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte(content), 0o600)
		if _, err := OpenStore(path); err == nil {
			t.Errorf("%s opened as a register", name)
		}
	}
}

func TestFailedSaveChangesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := OpenStore(filepath.Join(dir, "r.json"))
	if err != nil {
		t.Fatal(err)
	}
	name := func() (n string) { s.Read(func(r *recall.Register) { n = r.Settings.ClinicName }); return }
	set := func(to string, fail error) error {
		return s.Write(func(r *recall.Register) error { r.Settings.ClinicName = to; return fail })
	}
	if err := set("Good", nil); err != nil {
		t.Fatal(err)
	}
	if err := set("Rejected", errors.New("no")); err == nil || name() != "Good" {
		t.Fatalf("rejected edit left %q", name())
	}
	os.RemoveAll(dir)
	os.WriteFile(dir, nil, 0o600) // the folder is now a file, so every save fails
	if err := set("Unsaved", nil); err == nil || name() != "Good" {
		t.Fatalf("failed save left %q", name())
	}
}

// Review: a rebound site (evil.example resolving to 127.0.0.1) has the same
// origin as the tool, so the Origin check let it read and write the register.
func TestARequestByASiteNameIsRefused(t *testing.T) {
	h := newHarness(t)
	h.seed()
	for _, c := range []struct {
		method, host, origin, body string
	}{
		{"GET", "evil.example:20259", "", ""},
		{"POST", "evil.example:20259", "http://evil.example:20259", `{"name":"Rebound","addAnyway":true}`},
	} {
		req := httptest.NewRequest(c.method, "http://"+c.host+"/api/state", strings.NewReader(c.body))
		if c.method == "POST" {
			req = httptest.NewRequest(c.method, "http://"+c.host+"/api/patient", strings.NewReader(c.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", c.origin)
		}
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "Asha") {
			t.Fatalf("%s from %s = %d %s", c.method, c.host, rec.Code, rec.Body.String())
		}
	}
	for _, host := range []string{"127.0.0.1:20259", "localhost:20259", "[::1]:20259", "192.168.1.20:20259"} {
		req := httptest.NewRequest("GET", "http://"+host+"/api/state", nil)
		rec := httptest.NewRecorder()
		h.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET from %s = %d", host, rec.Code)
		}
	}
}

// Review: the print rule hid the "Today is ..." line, so a printed missed list
// said "7 days overdue" with no day it was counted from.
func TestPrintedListKeepsItsDate(t *testing.T) {
	css, err := fs.ReadFile(webFiles, "web/assets/app.css")
	if err != nil {
		t.Fatal(err)
	}
	print := string(css[bytes.Index(css, []byte("@media print")):])
	hidden := print[:strings.Index(print, "{ display: none")]
	if strings.Contains(hidden, ".todayline") {
		t.Fatalf("the print rule hides the date line: %s", hidden)
	}
}
