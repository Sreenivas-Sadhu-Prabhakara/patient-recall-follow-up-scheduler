package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/patient-recall-follow-up-scheduler/internal/recall"
)

const maxBodyBytes = 1 << 20

// Server wires the local interface and the JSON API over one Store. The
// interface is served from the binary and talks to /api on the same origin.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	// clock is time.Now outside tests. "Today" is read from it on every
	// request, never at start-up, so a tool left running overnight moves on.
	clock func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), clock: time.Now}
	s.mux.Handle("GET /", http.FileServerFS(ui))
	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/recall-date", s.handleRecallDate)
	s.mux.HandleFunc("GET /api/missed.csv", s.handleMissedCSV)
	s.mux.HandleFunc("POST /api/patient", s.handlePutPatient)
	s.mux.HandleFunc("POST /api/patient/erase", s.handleErase)
	s.mux.HandleFunc("POST /api/consent", s.handleConsent)
	s.mux.HandleFunc("POST /api/recall", s.handleAddRecall)
	s.mux.HandleFunc("POST /api/recall/event", s.handleEvent)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	// A site whose own name is pointed at 127.0.0.1 (DNS rebinding) shares
	// this origin, so the Origin check below cannot see it; only its Host
	// header gives it away. Reads are refused too: they are the patient list.
	if !localHost(r.Host) {
		writeError(w, http.StatusForbidden, errors.New("open this tool by its address, such as http://127.0.0.1:port, not by a site name"))
		return
	}
	// A page on another site in the same browser could otherwise post to this
	// loopback address. Every write must come from this tool's own page.
	if r.Method != http.MethodGet {
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			writeError(w, http.StatusForbidden, errors.New("requests from another site are refused"))
			return
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, errors.New("send JSON"))
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// localHost accepts an IP address (loopback, or a LAN address the clinic
// chose with -addr) or "localhost"; any other name may be a rebound site.
func localHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil
}

func (s *Server) today() (time.Time, recall.Date) {
	now := s.clock()
	return now, recall.NewDate(now.Year(), now.Month(), now.Day())
}

type patientView struct {
	recall.Patient
	Consent      map[recall.Channel]recall.ConsentState `json:"consentNow"`
	WithdrawnAll bool                                   `json:"withdrawnAll"`
	Recalls      []recallView                           `json:"recalls"`
}

type recallView struct {
	recall.Recall
	Status string       `json:"status"`
	State  recall.State `json:"state"`
}

type stateResponse struct {
	Today    recall.Date       `json:"today"`
	DataFile string            `json:"dataFile"`
	Settings recall.Settings   `json:"settings"`
	Patients []patientView     `json:"patients"`
	Kinds    []kindInfo        `json:"kinds"`
	DPDPFrom recall.Date       `json:"dpdpFrom"`
	Defaults map[string]int    `json:"defaults"`
	Channels map[string]string `json:"channels"`
}

type kindInfo struct {
	Code   recall.Kind `json:"code"`
	Phrase string      `json:"phrase"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	_, today := s.today()
	out := stateResponse{Today: today, DataFile: s.store.Path(), Patients: []patientView{}, DPDPFrom: recall.DPDPMainDutiesFrom,
		Defaults: map[string]int{"upcomingDays": recall.DefaultUpcomingDays}, Channels: map[string]string{}}
	for _, k := range recall.AllKinds() {
		out.Kinds = append(out.Kinds, kindInfo{Code: k, Phrase: k.Phrase()})
	}
	for _, c := range recall.AllChannels() {
		out.Channels[string(c)] = c.Label()
	}
	s.store.Read(func(reg *recall.Register) {
		out.Settings = reg.Settings
		for _, p := range reg.Patients {
			v := patientView{Patient: p, Consent: map[recall.Channel]recall.ConsentState{}, Recalls: []recallView{},
				WithdrawnAll: recall.WithdrawnAll(p.Consent, today)}
			for _, c := range recall.AllChannels() {
				v.Consent[c] = recall.ConsentOn(p.Consent, c, today)
			}
			for _, c := range reg.Recalls {
				if c.PatientID == p.ID {
					st := recall.Replay(c)
					v.Recalls = append(v.Recalls, recallView{Recall: c, Status: recall.StatusOn(st, today), State: st})
				}
			}
			out.Patients = append(out.Patients, v)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) board() recall.Board {
	_, today := s.today()
	var b recall.Board
	s.store.Read(func(reg *recall.Register) { b = reg.BoardOn(today) })
	return b
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.board())
}

func (s *Server) handleMissedCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+recall.MissedCSVName+`"`)
	_ = recall.WriteMissedCSV(w, s.board())
}

func (s *Server) handleRecallDate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, err := recall.ParseDate(q.Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	n, err := strconv.Atoi(strings.TrimSpace(q.Get("n")))
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a whole number", q.Get("n")))
		return
	}
	d, err := recall.After(from, n, q.Get("unit"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"date": d.String(), "long": d.Long()})
}

func (s *Server) handlePutPatient(w http.ResponseWriter, r *http.Request) {
	var in recall.PatientInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, _ := s.today()
	var saved recall.Patient
	err := s.store.Write(func(reg *recall.Register) error {
		var err error
		saved, err = reg.PutPatient(in, now)
		return err
	})
	var le *recall.LookalikeError
	if errors.As(err, &le) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "lookalikes": le.Matches})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type eraseRequest struct {
	ID string `json:"id"`
	// ConfirmName must repeat the patient's name, so an erasure cannot happen
	// from a mis-click on the wrong row.
	ConfirmName string `json:"confirmName"`
}

func (s *Server) handleErase(w http.ResponseWriter, r *http.Request) {
	var in eraseRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var n int
	if err := s.store.Write(func(reg *recall.Register) error {
		p, ok := reg.Patient(in.ID)
		if !ok {
			return fmt.Errorf("no patient %s on the register", in.ID)
		}
		if recall.NameKey(in.ConfirmName) != recall.NameKey(p.Name) {
			return fmt.Errorf("type the patient's name exactly to confirm the erasure")
		}
		var err error
		n, err = reg.ErasePatient(in.ID)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"erased": in.ID, "recalls": n})
}

type consentRequest struct {
	PatientID string `json:"patientId"`
	recall.ConsentEvent
}

func (s *Server) handleConsent(w http.ResponseWriter, r *http.Request) {
	var in consentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, today := s.today()
	in.Seq, in.RecordedAt = 0, time.Time{}
	var saved recall.ConsentEvent
	if err := s.store.Write(func(reg *recall.Register) error {
		var err error
		saved, err = reg.AddConsent(in.PatientID, in.ConsentEvent, now, today)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleAddRecall(w http.ResponseWriter, r *http.Request) {
	var in recall.RecallInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, today := s.today()
	var saved recall.Recall
	if err := s.store.Write(func(reg *recall.Register) error {
		var err error
		saved, err = reg.AddRecall(in, now, today)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recall": saved, "status": recall.StatusOn(recall.Replay(saved), today)})
}

func (s *Server) handleEvent(w http.ResponseWriter, r *http.Request) {
	var in recall.EventInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	now, today := s.today()
	var out recall.Prepared
	if err := s.store.Write(func(reg *recall.Register) error {
		var err error
		out, err = reg.RecordEvent(in, now, today)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	var in recall.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in.ClinicName, in.ClinicPhone = strings.TrimSpace(in.ClinicName), strings.TrimSpace(in.ClinicPhone)
	if err := in.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(reg *recall.Register) error {
		// Changing market changes how every locally written phone is read: a
		// 10-digit Indian mobile starting 9 reads as a valid Philippine one.
		// So a market change is refused while any phone is in local form.
		if in.Market != reg.Settings.Market {
			var local []string
			for _, p := range reg.Patients {
				t := strings.TrimSpace(p.Phone)
				if t != "" && !strings.HasPrefix(t, "+") && !strings.HasPrefix(t, "00") {
					local = append(local, p.Name+" ("+p.ID+")")
				}
			}
			if len(local) > 0 {
				return fmt.Errorf("nothing was saved: these phones are written in local form and would be read as %s numbers: %s. Write them with + and the country code first", in.Market.Label(), strings.Join(local, ", "))
			}
		}
		reg.Settings = in
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func decodeBody(r *http.Request, target any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
