package recall

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Channel is a way the clinic may contact a patient about a recall.
type Channel string

const (
	WhatsApp Channel = "whatsapp"
	SMS      Channel = "sms"
	Call     Channel = "call"
)

// AllChannels in the order the screens list them.
func AllChannels() []Channel { return []Channel{WhatsApp, SMS, Call} }

// ParseChannel reads one channel and nothing else.
func ParseChannel(raw string) (Channel, error) {
	for _, c := range AllChannels() {
		if string(c) == strings.ToLower(strings.TrimSpace(raw)) {
			return c, nil
		}
	}
	return "", fmt.Errorf("%q is not a channel: use whatsapp, sms or call", raw)
}

// Label is the channel's name on screen.
func (c Channel) Label() string {
	switch c {
	case WhatsApp:
		return "WhatsApp"
	case SMS:
		return "SMS"
	}
	return "phone call"
}

// Consent actions.
const (
	Grant    = "grant"
	Withdraw = "withdraw"
)

// ConsentEvent is one entry in a patient's consent log. The log is
// append-only: a withdrawal is a new entry, never an edit of the grant, so the
// record of what the patient agreed to and when survives every change.
//
// On is the day the patient (or their parent or guardian) agreed or withdrew,
// as the clinic asserts it; RecordedAt is when it was typed into this tool.
// The two are kept apart because a consent slip signed last week and entered
// today is normal, and the difference should be visible.
type ConsentEvent struct {
	Seq        int       `json:"seq"`
	Action     string    `json:"action"`
	Channels   []Channel `json:"channels"`
	On         Date      `json:"on"`
	NoticeOn   Date      `json:"noticeOn,omitempty"`
	GivenBy    string    `json:"givenBy,omitempty"`
	How        string    `json:"how,omitempty"`
	RecordedAt time.Time `json:"recordedAt"`
}

// ValidateConsent checks a new entry before it is appended. today is the
// clinic's day at the moment of entry: neither consent nor withdrawal can be
// recorded as happening in the future.
func ValidateConsent(e ConsentEvent, today Date) error {
	if e.Action != Grant && e.Action != Withdraw {
		return fmt.Errorf("%q is not grant or withdraw", e.Action)
	}
	if len(e.Channels) == 0 {
		return fmt.Errorf("choose at least one channel")
	}
	for _, c := range e.Channels {
		if _, err := ParseChannel(string(c)); err != nil {
			return err
		}
	}
	if e.On.Zero() {
		return fmt.Errorf("give the day this was said")
	}
	if e.On.After(today) {
		return fmt.Errorf("%s is after today (%s): record consent on or after the day it is given", e.On, today)
	}
	if e.Action == Grant {
		if e.NoticeOn.Zero() {
			return fmt.Errorf("give the day the patient was told what the clinic keeps and why: consent without that notice is not informed consent")
		}
		if e.NoticeOn.After(e.On) {
			return fmt.Errorf("the notice (%s) must be given on or before the day of consent (%s)", e.NoticeOn, e.On)
		}
		if strings.TrimSpace(e.GivenBy) == "" {
			return fmt.Errorf("say who gave consent: the patient, or the parent or guardian of a child")
		}
		if strings.TrimSpace(e.How) == "" {
			return fmt.Errorf("say how consent was recorded and where the record is kept")
		}
	}
	for _, f := range []string{e.GivenBy, e.How} {
		if len(f) > 300 {
			return fmt.Errorf("a consent note is limited to 300 characters")
		}
	}
	return nil
}

// ConsentState says, for one channel on one day, whether a reminder may be
// prepared and from which log entry that answer comes.
type ConsentState struct {
	Allowed bool   `json:"allowed"`
	FromSeq int    `json:"fromSeq,omitempty"`
	Why     string `json:"why"`
}

// ConsentOn replays the log for one channel. The answer is the latest entry,
// by the day it was said, on or before day; entries said on the same day are
// taken in the order they were recorded. Ordering by the day said rather than
// by recording order means a withdrawal typed in late still stops messages
// from the day the patient actually withdrew.
func ConsentOn(log []ConsentEvent, channel Channel, day Date) ConsentState {
	var touching []ConsentEvent
	for _, e := range log {
		for _, c := range e.Channels {
			if c == channel {
				touching = append(touching, e)
				break
			}
		}
	}
	sort.SliceStable(touching, func(i, j int) bool {
		if touching[i].On != touching[j].On {
			return touching[i].On.Before(touching[j].On)
		}
		return touching[i].Seq < touching[j].Seq
	})
	var last *ConsentEvent
	for i := range touching {
		if touching[i].On.After(day) {
			break
		}
		last = &touching[i]
	}
	switch {
	case last == nil && len(touching) > 0:
		return ConsentState{Why: fmt.Sprintf("consent for %s is recorded only from %s", channel.Label(), touching[0].On)}
	case last == nil:
		return ConsentState{Why: fmt.Sprintf("no consent recorded for %s", channel.Label())}
	case last.Action == Withdraw:
		return ConsentState{FromSeq: last.Seq, Why: fmt.Sprintf("%s consent withdrawn on %s", channel.Label(), last.On)}
	}
	return ConsentState{Allowed: true, FromSeq: last.Seq, Why: fmt.Sprintf("%s consent given on %s by %s", channel.Label(), last.On, last.GivenBy)}
}

// WithdrawnAll reports whether every channel the patient ever agreed to is
// withdrawn on day, which is when the screens offer to erase the record.
func WithdrawnAll(log []ConsentEvent, day Date) bool {
	any := false
	for _, c := range AllChannels() {
		s := ConsentOn(log, c, day)
		if s.Allowed {
			return false
		}
		if s.FromSeq != 0 {
			any = true
		}
	}
	return any
}
