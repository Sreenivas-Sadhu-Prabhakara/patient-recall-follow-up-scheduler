package recall

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Status of a recall on a day.
const (
	StUpcoming  = "upcoming"
	StDueToday  = "due-today"
	StMissed    = "missed"
	StAttended  = "attended"
	StCancelled = "cancelled"
)

// SentRecord is a message the clinic says it sent.
type SentRecord struct {
	Channel Channel `json:"channel"`
	On      Date    `json:"on"`
}

// State is a recall replayed from its history. Nothing in it is stored: it is
// worked out again from the events every time, so it cannot drift from them.
type State struct {
	Open     bool      `json:"open"`
	Closed   string    `json:"closed,omitempty"` // attended or cancelled
	ClosedOn Date      `json:"closedOn,omitempty"`
	Due      Date      `json:"due"`
	Prepared []Channel `json:"prepared"`
	// Sent is the latest message marked sent about the current due date. A
	// message about an earlier date that was then rescheduled does not count:
	// the patient has not been told the new date.
	Sent *SentRecord `json:"sent"`
}

// Replay walks a recall's history in the order it was recorded. Every event
// was checked against the state before it when it was recorded, so recording
// order is the order that has meaning ("attended", then "reopened").
func Replay(c Recall) State {
	st := State{Open: true, Due: c.DueOn, Prepared: []Channel{}}
	for _, e := range c.Events {
		switch e.Type {
		case EvRescheduled:
			st.Due = e.NewDue
		case EvAttended, EvCancelled:
			st.Open, st.Closed, st.ClosedOn = false, e.Type, e.On
		case EvReopened:
			st.Open, st.Closed, st.ClosedOn = true, "", Date{}
		}
	}
	for _, e := range c.Events {
		if e.ForDue != st.Due {
			continue
		}
		switch e.Type {
		case EvPrepared:
			if !hasChannel(st.Prepared, e.Channel) {
				st.Prepared = append(st.Prepared, e.Channel)
			}
		case EvSent:
			st.Sent = &SentRecord{Channel: e.Channel, On: e.On}
		}
	}
	return st
}

func hasChannel(list []Channel, c Channel) bool {
	for _, x := range list {
		if x == c {
			return true
		}
	}
	return false
}

// StatusOn is the recall's status on a day. A recall past its due day with no
// attendance recorded is missed from the very next day. There is no grace
// window: a grace window is a stretch of days on which a patient who did not
// come back appears on no list at all.
func StatusOn(st State, today Date) string {
	switch {
	case st.Closed != "":
		return st.Closed
	case st.Due.Before(today):
		return StMissed
	case st.Due == today:
		return StDueToday
	}
	return StUpcoming
}

// EventInput is one thing that happened to a recall, from the form.
type EventInput struct {
	RecallID string  `json:"recallId"`
	Type     string  `json:"type"`
	Channel  Channel `json:"channel"`
	On       Date    `json:"on"`
	NewDue   Date    `json:"newDue"`
	Note     string  `json:"note"`
}

// Prepared is what preparing a message gives back.
type Prepared struct {
	Event RecallEvent `json:"event"`
	Link  string      `json:"link"`
}

// RecordEvent appends one event to a recall, after checking it against the
// recall as it stands. today is taken at the moment of entry.
func (r *Register) RecordEvent(in EventInput, now time.Time, today Date) (Prepared, error) {
	c, ok := r.Recall(in.RecallID)
	if !ok {
		return Prepared{}, fmt.Errorf("no recall %s on the register", in.RecallID)
	}
	p, ok := r.Patient(c.PatientID)
	if !ok {
		return Prepared{}, fmt.Errorf("the patient for recall %s is not on the register", c.ID)
	}
	st := Replay(*c)
	in.Note = strings.TrimSpace(in.Note)
	if len(in.Note) > 300 {
		return Prepared{}, fmt.Errorf("a note is limited to 300 characters")
	}
	if in.On.Zero() {
		in.On = today
	}
	if in.On.After(today) {
		return Prepared{}, fmt.Errorf("%s is after today (%s): record what has happened, not what will", in.On, today)
	}
	if in.On.Before(AddDays(today, -3660)) {
		return Prepared{}, fmt.Errorf("%s is more than ten years ago", in.On)
	}
	ev := RecallEvent{Seq: len(c.Events) + 1, Type: in.Type, On: in.On, RecordedAt: now, Note: in.Note}
	needOpen := func() error {
		if !st.Open {
			return fmt.Errorf("this recall is already closed as %s on %s; reopen it first", st.Closed, st.ClosedOn)
		}
		return nil
	}
	needNote := func(what string) error {
		if in.Note == "" {
			return fmt.Errorf("say why the recall is being %s", what)
		}
		return nil
	}
	out := Prepared{}
	switch in.Type {
	case EvPrepared:
		if err := needOpen(); err != nil {
			return out, err
		}
		ch, err := ParseChannel(string(in.Channel))
		if err != nil {
			return out, err
		}
		ev.On = today // a message is prepared now, whatever the form said
		consent := ConsentOn(p.Consent, ch, today)
		if !consent.Allowed {
			return out, fmt.Errorf("nothing prepared: %s", consent.Why)
		}
		number, err := NormalisePhone(p.Phone, r.Settings.Market)
		if err != nil {
			return out, fmt.Errorf("nothing prepared: %w", err)
		}
		if ch != Call {
			text, err := Compose(r.Settings, *p, c.Kind, st.Due, today)
			if err != nil {
				return out, err
			}
			ev.Text = text
		}
		ev.Channel, ev.ForDue, ev.Phone, ev.ConsentSeq = ch, st.Due, number, consent.FromSeq
		out.Link = Link(ch, number, ev.Text)
	case EvSent:
		if err := needOpen(); err != nil {
			return out, err
		}
		ch, err := ParseChannel(string(in.Channel))
		if err != nil {
			return out, err
		}
		var prep *RecallEvent
		for i := range c.Events {
			e := &c.Events[i]
			if e.Type == EvPrepared && e.Channel == ch && e.ForDue == st.Due {
				prep = e
			}
		}
		if prep == nil {
			return out, fmt.Errorf("no %s message about the due date %s was prepared here; prepare it first, so the record shows what was sent and that consent allowed it", ch.Label(), st.Due)
		}
		if in.On.Before(prep.On) {
			return out, fmt.Errorf("it cannot have been sent on %s, before it was prepared on %s", in.On, prep.On)
		}
		ev.Channel, ev.ForDue = ch, st.Due
	case EvAttended:
		if err := needOpen(); err != nil {
			return out, err
		}
		// The visit that set the recall happens on the day it was set, so an
		// attendance on or before that day is most likely that same visit.
		if !in.On.After(c.SetOn) && in.Note == "" {
			return out, fmt.Errorf("the attendance is dated %s, on or before the day this recall was set (%s) — that is usually the visit that set it. If the patient really did come back for it, add a note saying so", in.On, c.SetOn)
		}
		ev.ForDue = st.Due
	case EvRescheduled:
		if err := needOpen(); err != nil {
			return out, err
		}
		if err := checkDue(in.NewDue, today); err != nil {
			return out, err
		}
		if in.NewDue == st.Due {
			return out, fmt.Errorf("the recall is already due on %s", st.Due)
		}
		if err := needNote("moved"); err != nil {
			return out, err
		}
		ev.ForDue, ev.NewDue = st.Due, in.NewDue
	case EvCancelled:
		if err := needOpen(); err != nil {
			return out, err
		}
		if err := needNote("cancelled"); err != nil {
			return out, err
		}
		ev.ForDue = st.Due
	case EvReopened:
		if st.Open {
			return out, fmt.Errorf("this recall is already open")
		}
		if err := needNote("reopened"); err != nil {
			return out, err
		}
		ev.ForDue = st.Due
	default:
		return out, fmt.Errorf("%q is not something that can be recorded against a recall", in.Type)
	}
	c.Events = append(c.Events, ev)
	out.Event = ev
	return out, nil
}

// ChannelOption is one way of reaching the patient, and whether it is open.
type ChannelOption struct {
	Channel Channel `json:"channel"`
	Label   string  `json:"label"`
	Allowed bool    `json:"allowed"`
	Why     string  `json:"why"`
}

// Row is one recall on a worklist, with everything the desk needs to act.
type Row struct {
	RecallID    string          `json:"recallId"`
	Kind        Kind            `json:"kind"`
	KindLabel   string          `json:"kindLabel"`
	Reason      string          `json:"reason"`
	SetOn       Date            `json:"setOn"`
	Status      string          `json:"status"`
	Days        int             `json:"days"` // overdue when missed, until when upcoming
	State       State           `json:"state"`
	PatientID   string          `json:"patientId"`
	PatientName string          `json:"patientName"`
	ContactName string          `json:"contactName"`
	Phone       string          `json:"phone"`
	PhoneError  string          `json:"phoneError"`
	Channels    []ChannelOption `json:"channels"`
	Lookalikes  []Lookalike     `json:"lookalikes"`
}

// Board is the clinic's day.
type Board struct {
	Today    Date  `json:"today"`
	DueToday []Row `json:"dueToday"`
	Missed   []Row `json:"missed"`
	Upcoming []Row `json:"upcoming"`
	Counts   struct {
		Open      int `json:"open"`
		Later     int `json:"later"`
		Attended  int `json:"attended"`
		Cancelled int `json:"cancelled"`
		// NotReachable counts rows on the board for which no channel is
		// open, so the desk knows how many need a different approach.
		NotReachable int `json:"notReachable"`
	} `json:"counts"`
	Horizon int `json:"horizon"`
}

// RowFor builds one row.
func (r *Register) RowFor(c Recall, today Date) Row {
	st := Replay(c)
	row := Row{RecallID: c.ID, Kind: c.Kind, KindLabel: c.Kind.Phrase(), Reason: c.Reason, SetOn: c.SetOn,
		Status: StatusOn(st, today), State: st, Channels: []ChannelOption{}, Lookalikes: []Lookalike{}}
	switch row.Status {
	case StMissed:
		row.Days = DaysBetween(st.Due, today)
	case StUpcoming:
		row.Days = DaysBetween(today, st.Due)
	}
	p, ok := r.Patient(c.PatientID)
	if !ok {
		row.PatientName = "(patient not on the register)"
		return row
	}
	row.PatientID, row.PatientName, row.ContactName, row.Phone = p.ID, p.Name, p.ContactName, p.Phone
	if _, err := NormalisePhone(p.Phone, r.Settings.Market); err != nil {
		row.PhoneError = err.Error()
	}
	for _, ch := range AllChannels() {
		s := ConsentOn(p.Consent, ch, today)
		row.Channels = append(row.Channels, ChannelOption{Channel: ch, Label: ch.Label(), Allowed: s.Allowed && row.PhoneError == "", Why: s.Why})
	}
	row.Lookalikes = r.Lookalikes(p.Name, p.Phone, p.ID)
	return row
}

func reachable(row Row) bool {
	for _, c := range row.Channels {
		if c.Allowed {
			return true
		}
	}
	return false
}

// BoardOn builds the three worklists. Every open recall lands in exactly one
// of due today, missed, upcoming or "later" (counted), whether or not the
// patient can be messaged: a patient with no consent still needs following
// up, by whatever means the clinic has.
func (r *Register) BoardOn(today Date) Board {
	b := Board{Today: today, DueToday: []Row{}, Missed: []Row{}, Upcoming: []Row{}, Horizon: r.Settings.UpcomingDays}
	horizon := AddDays(today, r.Settings.UpcomingDays)
	for _, c := range r.Recalls {
		row := r.RowFor(c, today)
		switch row.Status {
		case StAttended:
			b.Counts.Attended++
			continue
		case StCancelled:
			b.Counts.Cancelled++
			continue
		}
		b.Counts.Open++
		switch {
		case row.Status == StMissed:
			b.Missed = append(b.Missed, row)
		case row.Status == StDueToday:
			b.DueToday = append(b.DueToday, row)
		case !row.State.Due.After(horizon):
			b.Upcoming = append(b.Upcoming, row)
		default:
			b.Counts.Later++
			continue
		}
		if !reachable(row) {
			b.Counts.NotReachable++
		}
	}
	sort.SliceStable(b.Missed, func(i, j int) bool { return b.Missed[i].Days > b.Missed[j].Days })
	sort.SliceStable(b.Upcoming, func(i, j int) bool { return b.Upcoming[i].Days < b.Upcoming[j].Days })
	return b
}
