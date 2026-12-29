package recall

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Settings are the clinic's own details. Every figure here is the clinic's
// choice; no authority prescribes any of them.
type Settings struct {
	ClinicName   string `json:"clinicName"`
	ClinicPhone  string `json:"clinicPhone"`
	Market       Market `json:"market"`
	UpcomingDays int    `json:"upcomingDays"`
}

// DefaultUpcomingDays is this tool's own convention for the look-ahead list.
const DefaultUpcomingDays = 14

// Validate checks settings before they are saved.
func (s Settings) Validate() error {
	if _, err := ParseMarket(string(s.Market)); err != nil {
		return err
	}
	if s.UpcomingDays < 1 || s.UpcomingDays > 366 {
		return fmt.Errorf("the look-ahead must be 1 to 366 days, not %d", s.UpcomingDays)
	}
	if len(s.ClinicName) > 120 || len(s.ClinicPhone) > 40 {
		return fmt.Errorf("the clinic name or phone is too long")
	}
	return nil
}

// Patient is a person the clinic may recall. ContactName is who receives the
// reminder when it is not the patient: the parent of a child at a paediatric
// clinic, say. There is no diagnosis field: the recall's reason is kept, but
// never put in a message.
type Patient struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	ContactName string         `json:"contactName,omitempty"`
	Phone       string         `json:"phone"`
	CreatedAt   time.Time      `json:"createdAt"`
	Consent     []ConsentEvent `json:"consent"`
}

// Kind is the sort of visit a recall is for. The words of the kind, never the
// reason, are what a message says.
type Kind string

const (
	FollowUp     Kind = "followup"
	Immunization Kind = "immunization"
	Test         Kind = "test"
	Review       Kind = "review"
	Other        Kind = "other"
)

// AllKinds in screen order.
func AllKinds() []Kind { return []Kind{FollowUp, Review, Test, Immunization, Other} }

// Phrase is how a message refers to the visit.
func (k Kind) Phrase() string {
	switch k {
	case FollowUp:
		return "follow-up visit"
	case Review:
		return "check-up"
	case Test:
		return "test"
	case Immunization:
		return "vaccination"
	}
	return "appointment"
}

// ParseKind reads one kind and nothing else.
func ParseKind(raw string) (Kind, error) {
	for _, k := range AllKinds() {
		if string(k) == strings.TrimSpace(raw) {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not a kind of recall", raw)
}

// Recall event types. The history of a recall is append-only: nothing is
// edited and nothing is deleted short of erasing the patient.
const (
	EvPrepared    = "prepared"
	EvSent        = "sent"
	EvAttended    = "attended"
	EvRescheduled = "rescheduled"
	EvCancelled   = "cancelled"
	EvReopened    = "reopened"
)

// RecallEvent is one entry in a recall's history. On is the day the clinic
// says it happened; RecordedAt is when it was typed in.
type RecallEvent struct {
	Seq        int       `json:"seq"`
	Type       string    `json:"type"`
	On         Date      `json:"on"`
	RecordedAt time.Time `json:"recordedAt"`
	Channel    Channel   `json:"channel,omitempty"`
	NewDue     Date      `json:"newDue,omitempty"`
	Note       string    `json:"note,omitempty"`
	// For a prepared message: the due date it was about, the number it was
	// addressed to, the consent entry that allowed it and the text itself, as
	// they stood then. A later change to the patient's phone or consent cannot
	// rewrite what this entry says happened.
	ForDue     Date   `json:"forDue,omitempty"`
	Phone      string `json:"phone,omitempty"`
	ConsentSeq int    `json:"consentSeq,omitempty"`
	Text       string `json:"text,omitempty"`
}

// Recall is one "come back on this day for this" against a patient.
type Recall struct {
	ID        string        `json:"id"`
	PatientID string        `json:"patientId"`
	Kind      Kind          `json:"kind"`
	Reason    string        `json:"reason"`
	DueOn     Date          `json:"dueOn"`
	SetOn     Date          `json:"setOn"`
	CreatedAt time.Time     `json:"createdAt"`
	Events    []RecallEvent `json:"events"`
}

// Register is everything in the data file.
type Register struct {
	Version     int       `json:"version"`
	Settings    Settings  `json:"settings"`
	Patients    []Patient `json:"patients"`
	Recalls     []Recall  `json:"recalls"`
	NextPatient int       `json:"nextPatient"`
	NextRecall  int       `json:"nextRecall"`
}

// New is an empty register.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills defaults and makes sure an ID is never reused, even after
// an erasure, so nothing left anywhere can attach to the wrong person.
func (r *Register) Normalise() {
	if r.Version == 0 {
		r.Version = 1
	}
	if r.Settings.Market == "" {
		r.Settings.Market = India
	}
	if r.Settings.UpcomingDays == 0 {
		r.Settings.UpcomingDays = DefaultUpcomingDays
	}
	if r.Patients == nil {
		r.Patients = []Patient{}
	}
	if r.Recalls == nil {
		r.Recalls = []Recall{}
	}
	for _, p := range r.Patients {
		if n := idNumber(p.ID); n >= r.NextPatient {
			r.NextPatient = n + 1
		}
	}
	for _, c := range r.Recalls {
		if n := idNumber(c.ID); n >= r.NextRecall {
			r.NextRecall = n + 1
		}
	}
	if r.NextPatient < 1 {
		r.NextPatient = 1
	}
	if r.NextRecall < 1 {
		r.NextRecall = 1
	}
}

func idNumber(id string) int {
	n, _ := strconv.Atoi(strings.TrimLeft(id, "pr"))
	return n
}

// Patient finds one patient.
func (r *Register) Patient(id string) (*Patient, bool) {
	for i := range r.Patients {
		if r.Patients[i].ID == id {
			return &r.Patients[i], true
		}
	}
	return nil, false
}

// Recall finds one recall.
func (r *Register) Recall(id string) (*Recall, bool) {
	for i := range r.Recalls {
		if r.Recalls[i].ID == id {
			return &r.Recalls[i], true
		}
	}
	return nil, false
}

// NameKey is a name with case, spaces and punctuation removed, so "Asha Rao",
// "asha  rao" and "Asha-Rao." are one key.
func NameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Lookalike is another patient who may be the same person, or share a phone.
type Lookalike struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Why  string `json:"why"`
}

// Lookalikes lists other patients with the same name key or the same phone
// once normalised. A shared phone is normal for siblings at a paediatric
// clinic, so it is shown, never merged.
func (r *Register) Lookalikes(name, phone, exceptID string) []Lookalike {
	out := []Lookalike{}
	key := NameKey(name)
	num, numErr := NormalisePhone(phone, r.Settings.Market)
	for _, p := range r.Patients {
		if p.ID == exceptID {
			continue
		}
		var why []string
		if key != "" && NameKey(p.Name) == key {
			why = append(why, "same name")
		}
		if numErr == nil {
			if other, err := NormalisePhone(p.Phone, r.Settings.Market); err == nil && other == num {
				why = append(why, "same phone")
			}
		}
		if len(why) > 0 {
			out = append(out, Lookalike{ID: p.ID, Name: p.Name, Why: strings.Join(why, " and ")})
		}
	}
	return out
}

// PatientInput is what the form sends. Consent is recorded separately.
type PatientInput struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContactName string `json:"contactName"`
	Phone       string `json:"phone"`
	// AddAnyway confirms the clinic has seen the look-alikes and this is a
	// different person.
	AddAnyway bool `json:"addAnyway"`
}

// LookalikeError refuses a save until the clinic has looked at who else it
// might be.
type LookalikeError struct{ Matches []Lookalike }

func (e *LookalikeError) Error() string {
	var parts []string
	for _, m := range e.Matches {
		parts = append(parts, fmt.Sprintf("%s (%s, %s)", m.Name, m.ID, m.Why))
	}
	return "this may be a patient already on the register: " + strings.Join(parts, "; ") + ". Open that record instead, or confirm this is a different person"
}

// PutPatient adds a patient or updates the name, contact or phone of one.
func (r *Register) PutPatient(in PatientInput, now time.Time) (Patient, error) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.ContactName = strings.Join(strings.Fields(in.ContactName), " ")
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" {
		return Patient{}, fmt.Errorf("give the patient's name")
	}
	if len(in.Name) > 120 || len(in.ContactName) > 120 || len(in.Phone) > 40 {
		return Patient{}, fmt.Errorf("a name or phone is too long")
	}
	if in.Phone != "" {
		if _, err := NormalisePhone(in.Phone, r.Settings.Market); err != nil {
			return Patient{}, err
		}
	}
	if in.ID == "" {
		if m := r.Lookalikes(in.Name, in.Phone, ""); len(m) > 0 && !in.AddAnyway {
			return Patient{}, &LookalikeError{Matches: m}
		}
		p := Patient{ID: "p" + strconv.Itoa(r.NextPatient), Name: in.Name, ContactName: in.ContactName,
			Phone: in.Phone, CreatedAt: now, Consent: []ConsentEvent{}}
		r.NextPatient++
		r.Patients = append(r.Patients, p)
		return p, nil
	}
	p, ok := r.Patient(in.ID)
	if !ok {
		return Patient{}, fmt.Errorf("no patient %s on the register", in.ID)
	}
	if m := r.Lookalikes(in.Name, in.Phone, in.ID); len(m) > 0 && !in.AddAnyway {
		return Patient{}, &LookalikeError{Matches: m}
	}
	p.Name, p.ContactName, p.Phone = in.Name, in.ContactName, in.Phone
	return *p, nil
}

// AddConsent appends one entry to a patient's consent log.
func (r *Register) AddConsent(patientID string, e ConsentEvent, now time.Time, today Date) (ConsentEvent, error) {
	p, ok := r.Patient(patientID)
	if !ok {
		return ConsentEvent{}, fmt.Errorf("no patient %s on the register", patientID)
	}
	e.GivenBy, e.How = strings.TrimSpace(e.GivenBy), strings.TrimSpace(e.How)
	seen := map[Channel]bool{}
	var chans []Channel
	for _, c := range e.Channels {
		if !seen[c] {
			seen[c] = true
			chans = append(chans, c)
		}
	}
	e.Channels = chans
	if e.Action == Withdraw {
		e.NoticeOn = Date{}
	}
	if err := ValidateConsent(e, today); err != nil {
		return ConsentEvent{}, err
	}
	e.Seq = len(p.Consent) + 1
	e.RecordedAt = now
	p.Consent = append(p.Consent, e)
	return e, nil
}

// ErasePatient removes a patient and every recall and message record under
// them from the register: the person's right to erasure. It returns how many
// recalls went with them.
func (r *Register) ErasePatient(id string) (int, error) {
	if _, ok := r.Patient(id); !ok {
		return 0, fmt.Errorf("no patient %s on the register", id)
	}
	kept := r.Patients[:0]
	for _, p := range r.Patients {
		if p.ID != id {
			kept = append(kept, p)
		}
	}
	r.Patients = kept
	n := 0
	keptR := r.Recalls[:0]
	for _, c := range r.Recalls {
		if c.PatientID == id {
			n++
			continue
		}
		keptR = append(keptR, c)
	}
	r.Recalls = keptR
	return n, nil
}

// RecallInput is a new recall from the form.
type RecallInput struct {
	PatientID string `json:"patientId"`
	Kind      Kind   `json:"kind"`
	Reason    string `json:"reason"`
	DueOn     Date   `json:"dueOn"`
}

// AddRecall sets a new recall. A due date already past is allowed — a clinic
// putting in its paper book will have some — and it goes straight onto the
// missed list, which the screen says.
func (r *Register) AddRecall(in RecallInput, now time.Time, today Date) (Recall, error) {
	if _, ok := r.Patient(in.PatientID); !ok {
		return Recall{}, fmt.Errorf("choose a patient on the register")
	}
	if _, err := ParseKind(string(in.Kind)); err != nil {
		return Recall{}, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if in.Reason == "" {
		return Recall{}, fmt.Errorf("give the reason for the recall, for the clinic's own eyes; it is never put in a message")
	}
	if len(in.Reason) > 300 {
		return Recall{}, fmt.Errorf("the reason is limited to 300 characters")
	}
	if err := checkDue(in.DueOn, today); err != nil {
		return Recall{}, err
	}
	c := Recall{ID: "r" + strconv.Itoa(r.NextRecall), PatientID: in.PatientID, Kind: in.Kind,
		Reason: in.Reason, DueOn: in.DueOn, SetOn: today, CreatedAt: now, Events: []RecallEvent{}}
	r.NextRecall++
	r.Recalls = append(r.Recalls, c)
	return c, nil
}

func checkDue(d, today Date) error {
	if d.Zero() {
		return fmt.Errorf("give the date the patient is due back")
	}
	if d.Before(AddDays(today, -3660)) || d.After(AddDays(today, 3660)) {
		return fmt.Errorf("%s is more than ten years from today", d)
	}
	return nil
}
