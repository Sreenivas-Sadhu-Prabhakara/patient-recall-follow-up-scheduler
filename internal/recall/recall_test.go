package recall

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var now = time.Date(2027, 1, 10, 9, 0, 0, 0, time.Local)
var day = MustDate("2027-01-10")

// fixture: a clinic, one patient with WhatsApp consent, one recall due on d.
func fixture(t *testing.T, due string) (*Register, Patient, Recall) {
	t.Helper()
	r := New()
	r.Settings.ClinicName = "Sunrise Clinic"
	r.Settings.ClinicPhone = "080 1234 5678"
	p, err := r.PutPatient(PatientInput{Name: "Asha Rao", Phone: "98450 12345"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.AddConsent(p.ID, ConsentEvent{Action: Grant, Channels: []Channel{WhatsApp}, On: MustDate("2027-01-02"),
		NoticeOn: MustDate("2027-01-02"), GivenBy: "patient", How: "signed slip, consent folder"}, now, day); err != nil {
		t.Fatal(err)
	}
	c, err := r.AddRecall(RecallInput{PatientID: p.ID, Kind: FollowUp, Reason: "HbA1c high, review metformin", DueOn: MustDate(due)}, now, MustDate("2027-01-02"))
	if err != nil {
		t.Fatal(err)
	}
	return r, p, c
}

// ---- Risk 5: date arithmetic ----

func TestAddMonthsClampsToMonthEnd(t *testing.T) {
	cases := map[string]string{
		"2027-01-31 1": "2027-02-28",
		"2028-01-31 1": "2028-02-29",
		"2026-11-30 3": "2027-02-28",
		"2027-03-31 1": "2027-04-30",
		"2027-01-15 6": "2027-07-15",
		"2027-12-31 2": "2028-02-29",
	}
	for in, want := range cases {
		f := strings.Fields(in)
		n := map[string]int{"1": 1, "3": 3, "6": 6, "2": 2}[f[1]]
		if got := AddMonths(MustDate(f[0]), n).String(); got != want {
			t.Errorf("%s + %d months = %s, want %s", f[0], n, got, want)
		}
	}
	if d, _ := After(MustDate("2027-02-25"), 1, UnitWeeks); d.String() != "2027-03-04" {
		t.Errorf("1 week after 25 Feb 2027 = %s", d)
	}
	if _, err := After(MustDate("2027-02-25"), 0, UnitDays); err == nil {
		t.Error("an interval of 0 was accepted")
	}
	if _, err := After(MustDate("2027-02-25"), 2, "fortnights"); err == nil {
		t.Error("an unknown unit was accepted")
	}
}

func TestParseDateRefusesImpossibleDays(t *testing.T) {
	for _, s := range []string{"2027-02-29", "2027-13-01", "10/01/2027", "2027-1-5"} {
		if _, err := ParseDate(s); err == nil {
			t.Errorf("%q parsed", s)
		}
	}
	if d := MustDate("2028-02-29"); d.Long() != "Tue 29 Feb 2028" {
		t.Errorf("long form %q", d.Long())
	}
}

// ---- Risk 3: a wrong number ----

func TestNormalisePhone(t *testing.T) {
	ok := []struct {
		raw  string
		m    Market
		want string
	}{
		{"98450 12345", India, "919845012345"},
		{"098450-12345", India, "919845012345"},
		{"+91 98450 12345", India, "919845012345"},
		{"919845012345", India, "919845012345"},
		{"0917 123 4567", Philippines, "639171234567"},
		{"9171234567", Philippines, "639171234567"},
		{"+63 917 123 4567", Philippines, "639171234567"},
		{"+44 7700 900123", India, "447700900123"},
		{"0044 7700 900123", Philippines, "447700900123"},
	}
	for _, c := range ok {
		got, err := NormalisePhone(c.raw, c.m)
		if err != nil || got != c.want {
			t.Errorf("%q (%s) = %q, %v; want %q", c.raw, c.m, got, err, c.want)
		}
	}
	bad := []struct {
		raw string
		m   Market
	}{
		{"91984501234", India},        // 11 digits: a digit dropped after 91
		{"9845012345 6", India},       // one too many
		{"+91 98450 1234", India},     // one too few after the code
		{"080 2345 678", India},       // landline: 0 + 9 digits (an 080 + 8-digit landline is shaped like a mobile and cannot be told apart)
		{"5845012345", India},         // Indian mobiles start 6-9
		{"02 8123 4567", Philippines}, // Manila landline
		{"0817 123 4567", Philippines},
		{"+63 917 123 456", Philippines},
		{"98450x12345", India},
		{"", India},
		{"+1234", India},
	}
	for _, c := range bad {
		if got, err := NormalisePhone(c.raw, c.m); err == nil {
			t.Errorf("%q (%s) accepted as %q", c.raw, c.m, got)
		}
	}
}

// ---- Risk 2: consent ----

func TestConsentIsPerChannelAndWithdrawalStopsIt(t *testing.T) {
	log := []ConsentEvent{
		{Seq: 1, Action: Grant, Channels: []Channel{WhatsApp, Call}, On: MustDate("2027-01-02"), GivenBy: "patient"},
	}
	if !ConsentOn(log, WhatsApp, day).Allowed {
		t.Fatal("WhatsApp consent not seen")
	}
	if s := ConsentOn(log, SMS, day); s.Allowed || !strings.Contains(s.Why, "no consent") {
		t.Fatalf("SMS allowed on WhatsApp consent: %+v", s)
	}
	if ConsentOn(log, WhatsApp, MustDate("2027-01-01")).Allowed {
		t.Fatal("consent applied before the day it was given")
	}
	log = append(log, ConsentEvent{Seq: 2, Action: Withdraw, Channels: []Channel{WhatsApp}, On: MustDate("2027-01-08")})
	if s := ConsentOn(log, WhatsApp, day); s.Allowed || !strings.Contains(s.Why, "withdrawn on 2027-01-08") {
		t.Fatalf("withdrawn consent still allowed: %+v", s)
	}
	if !ConsentOn(log, Call, day).Allowed {
		t.Fatal("withdrawing WhatsApp withdrew the call consent too")
	}
	if WithdrawnAll(log, day) {
		t.Fatal("called everything withdrawn while a call is still allowed")
	}
}

// Trap 16: a withdrawal typed in after a later re-grant must give the same
// answer as one typed in order.
func TestConsentReplayIgnoresRecordingOrder(t *testing.T) {
	g := ConsentEvent{Action: Grant, Channels: []Channel{SMS}, On: MustDate("2027-01-01"), GivenBy: "mother"}
	w := ConsentEvent{Action: Withdraw, Channels: []Channel{SMS}, On: MustDate("2027-01-05")}
	inOrder := []ConsentEvent{g, w}
	inOrder[0].Seq, inOrder[1].Seq = 1, 2
	late := []ConsentEvent{w, g}
	late[0].Seq, late[1].Seq = 1, 2
	for _, d := range []string{"2027-01-03", "2027-01-05", "2027-01-09"} {
		a, b := ConsentOn(inOrder, SMS, MustDate(d)).Allowed, ConsentOn(late, SMS, MustDate(d)).Allowed
		if a != b {
			t.Errorf("%s: in order %v, recorded late %v", d, a, b)
		}
	}
	if ConsentOn(late, SMS, MustDate("2027-01-09")).Allowed {
		t.Error("a late-recorded withdrawal was ignored")
	}
}

func TestConsentNeedsNoticeWhoAndHowAndNoFutureDate(t *testing.T) {
	base := ConsentEvent{Action: Grant, Channels: []Channel{SMS}, On: day, NoticeOn: day, GivenBy: "patient", How: "verbal, noted in register"}
	if err := ValidateConsent(base, day); err != nil {
		t.Fatal(err)
	}
	bad := []func(e *ConsentEvent){
		func(e *ConsentEvent) { e.NoticeOn = Date{} },
		func(e *ConsentEvent) { e.NoticeOn = AddDays(day, 1); e.On = day },
		func(e *ConsentEvent) { e.On = AddDays(day, 1) },
		func(e *ConsentEvent) { e.GivenBy = " " },
		func(e *ConsentEvent) { e.How = "" },
		func(e *ConsentEvent) { e.Channels = nil },
		func(e *ConsentEvent) { e.Channels = []Channel{"email"} },
	}
	for i, f := range bad {
		e := base
		f(&e)
		if err := ValidateConsent(e, day); err == nil {
			t.Errorf("bad consent %d accepted", i)
		}
	}
}

func TestNoConsentNoMessageButStillOnTheMissedList(t *testing.T) {
	r, _, _ := fixture(t, "2027-01-05")
	p2, _ := r.PutPatient(PatientInput{Name: "Ravi Kumar", Phone: "9900011122"}, now)
	c2, _ := r.AddRecall(RecallInput{PatientID: p2.ID, Kind: Test, Reason: "lipid profile", DueOn: MustDate("2027-01-04")}, now, MustDate("2027-01-02"))
	if _, err := r.RecordEvent(EventInput{RecallID: c2.ID, Type: EvPrepared, Channel: WhatsApp}, now, day); err == nil {
		t.Fatal("a message was prepared with no consent")
	}
	b := r.BoardOn(day)
	if len(b.Missed) != 2 || b.Counts.NotReachable != 1 {
		t.Fatalf("missed %d, not reachable %d; want 2 and 1", len(b.Missed), b.Counts.NotReachable)
	}
	if b.Missed[0].RecallID != c2.ID || b.Missed[0].Days != 6 {
		t.Fatalf("most overdue first: got %s %d days", b.Missed[0].RecallID, b.Missed[0].Days)
	}
}

// ---- Risk 1: prepared is not sent ----

func TestPreparedIsNotSentAndSentNeedsPrepared(t *testing.T) {
	r, _, c := fixture(t, "2027-01-10")
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: WhatsApp}, now, day); err == nil {
		t.Fatal("marked sent with nothing prepared")
	}
	got, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvPrepared, Channel: WhatsApp}, now, day)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Link, "https://wa.me/919845012345?text=Hello%20Asha%2C") {
		t.Fatalf("link %q", got.Link)
	}
	if got.Event.ConsentSeq != 1 || got.Event.Phone != "919845012345" {
		t.Fatalf("snapshot missing: %+v", got.Event)
	}
	row := r.BoardOn(day).DueToday[0]
	if row.State.Sent != nil || len(row.State.Prepared) != 1 {
		t.Fatalf("prepared shown as sent: %+v", row.State)
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: SMS}, now, day); err == nil {
		t.Fatal("marked sent on a channel never prepared")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: WhatsApp, On: AddDays(day, 1)}, now, day); err == nil {
		t.Fatal("marked sent tomorrow")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: WhatsApp}, now, day); err != nil {
		t.Fatal(err)
	}
	if s := r.BoardOn(day).DueToday[0].State.Sent; s == nil || s.Channel != WhatsApp {
		t.Fatalf("sent not recorded: %+v", s)
	}
}

func TestRescheduleNeedsANewReminder(t *testing.T) {
	r, _, c := fixture(t, "2027-01-10")
	r.RecordEvent(EventInput{RecallID: c.ID, Type: EvPrepared, Channel: WhatsApp}, now, day)
	r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: WhatsApp}, now, day)
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvRescheduled, NewDue: MustDate("2027-01-20")}, now, day); err == nil {
		t.Fatal("rescheduled with no reason")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvRescheduled, NewDue: MustDate("2027-01-20"), Note: "patient travelling"}, now, day); err != nil {
		t.Fatal(err)
	}
	b := r.BoardOn(day)
	if len(b.Upcoming) != 1 || b.Upcoming[0].State.Sent != nil || b.Upcoming[0].State.Due.String() != "2027-01-20" {
		t.Fatalf("the reminder about the old date still counts for the new one: %+v", b.Upcoming)
	}
}

// ---- Risk 4: the missed list never reads falsely clear ----

func TestMissedFromTheDayAfterWithNoGrace(t *testing.T) {
	r, _, c := fixture(t, "2027-01-09")
	if s := r.RowFor(*r.mustRecall(c.ID), MustDate("2027-01-09")).Status; s != StDueToday {
		t.Fatalf("on the due day: %s", s)
	}
	row := r.RowFor(*r.mustRecall(c.ID), day)
	if row.Status != StMissed || row.Days != 1 {
		t.Fatalf("day after: %s %d", row.Status, row.Days)
	}
	// A reminder sent does not take it off the missed list: only a visit does.
	r.RecordEvent(EventInput{RecallID: c.ID, Type: EvPrepared, Channel: WhatsApp}, now, day)
	r.RecordEvent(EventInput{RecallID: c.ID, Type: EvSent, Channel: WhatsApp}, now, day)
	if len(r.BoardOn(day).Missed) != 1 {
		t.Fatal("sending a reminder cleared the missed recall")
	}
}

func TestAttendanceClosesAndReopenRestores(t *testing.T) {
	r, _, c := fixture(t, "2027-01-08")
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvAttended, On: MustDate("2027-01-02")}, now, day); err == nil {
		t.Fatal("the visit that set the recall closed it")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvAttended, On: AddDays(day, 1)}, now, day); err == nil {
		t.Fatal("a future attendance was recorded")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvAttended, On: MustDate("2027-01-09")}, now, day); err != nil {
		t.Fatal(err)
	}
	b := r.BoardOn(day)
	if len(b.Missed) != 0 || b.Counts.Attended != 1 || b.Counts.Open != 0 {
		t.Fatalf("after attendance: %+v", b.Counts)
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvPrepared, Channel: WhatsApp}, now, day); err == nil {
		t.Fatal("a reminder prepared for a closed recall")
	}
	if _, err := r.RecordEvent(EventInput{RecallID: c.ID, Type: EvReopened, Note: "marked on the wrong patient"}, now, day); err != nil {
		t.Fatal(err)
	}
	if len(r.BoardOn(day).Missed) != 1 {
		t.Fatal("reopened recall not back on the missed list")
	}
	if n := len(r.mustRecall(c.ID).Events); n != 2 {
		t.Fatalf("history has %d entries; the mistaken attendance must stay visible", n)
	}
}

func TestEveryOpenRecallIsOnOneList(t *testing.T) {
	r, p, _ := fixture(t, "2027-01-03")
	for _, d := range []string{"2027-01-10", "2027-01-11", "2027-01-24", "2027-01-25", "2027-06-01"} {
		if _, err := r.AddRecall(RecallInput{PatientID: p.ID, Kind: Review, Reason: "bp", DueOn: MustDate(d)}, now, day); err != nil {
			t.Fatal(err)
		}
	}
	b := r.BoardOn(day) // horizon 14 days: through 24 Jan
	if len(b.Missed) != 1 || len(b.DueToday) != 1 || len(b.Upcoming) != 2 || b.Counts.Later != 2 || b.Counts.Open != 6 {
		t.Fatalf("missed %d today %d upcoming %d later %d open %d", len(b.Missed), len(b.DueToday), len(b.Upcoming), b.Counts.Later, b.Counts.Open)
	}
}

// ---- Risk 6: one person typed two ways; the message leaking the reason ----

func TestLookalikesBlockADuplicateUntilConfirmed(t *testing.T) {
	r, p, _ := fixture(t, "2027-01-20")
	_, err := r.PutPatient(PatientInput{Name: "asha  RAO.", Phone: "7000000001"}, now)
	var le *LookalikeError
	if !errors.As(err, &le) || le.Matches[0].ID != p.ID || le.Matches[0].Why != "same name" {
		t.Fatalf("name look-alike not caught: %v", err)
	}
	_, err = r.PutPatient(PatientInput{Name: "Meera Rao", Phone: "+91 98450-12345"}, now)
	if !errors.As(err, &le) || le.Matches[0].Why != "same phone" {
		t.Fatalf("phone look-alike not caught: %v", err)
	}
	m, err := r.PutPatient(PatientInput{Name: "Meera Rao", ContactName: "Asha Rao", Phone: "+91 98450-12345", AddAnyway: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := r.AddRecall(RecallInput{PatientID: m.ID, Kind: Immunization, Reason: "MR dose 2", DueOn: MustDate("2027-01-03")}, now, MustDate("2027-01-02"))
	row := r.RowFor(*r.mustRecall(c.ID), day)
	if len(row.Lookalikes) != 1 || row.Lookalikes[0].ID != p.ID {
		t.Fatalf("the shared phone is not shown on the row: %+v", row.Lookalikes)
	}
}

func TestMessageNeverCarriesTheReason(t *testing.T) {
	r, p, c := fixture(t, "2027-01-10")
	text, err := Compose(r.Settings, p, c.Kind, c.DueOn, day)
	if err != nil {
		t.Fatal(err)
	}
	want := "Hello Asha, this is Sunrise Clinic. Your follow-up visit is due today, Sun 10 Jan 2027. Please call 080 1234 5678 to book a time. If you would rather not get these reminders, tell us and we will stop."
	if text != want {
		t.Fatalf("text\n%s\nwant\n%s", text, want)
	}
	for _, w := range []string{"HbA1c", "metformin", "high"} {
		if strings.Contains(text, w) {
			t.Fatalf("the clinical reason leaked: %q", w)
		}
	}
	child := Patient{Name: "Meera Rao", ContactName: "Asha"}
	text, _ = Compose(r.Settings, child, Immunization, MustDate("2027-01-04"), day)
	if !strings.HasPrefix(text, "Hello Asha, this is Sunrise Clinic. Meera's vaccination was due on Mon 4 Jan 2027") {
		t.Fatalf("guardian message: %s", text)
	}
	r.Settings.ClinicName = " "
	if _, err := Compose(r.Settings, p, c.Kind, c.DueOn, day); err == nil {
		t.Fatal("a message from an unnamed clinic was composed")
	}
}

// Review: capital() cut the first byte, so a child's name starting with Ñ or
// written in Devanagari reached the parent as "���र्जुन's vaccination".
func TestMessageKeepsANonLatinNameIntact(t *testing.T) {
	r, _, _ := fixture(t, "2027-01-10")
	for name, want := range map[string]string{"अर्जुन Rao": "अर्जुन's", "Ñora Cruz": "Ñora's", "ñino": "Ñino's", "émile": "Émile's"} {
		text, err := Compose(r.Settings, Patient{Name: name, ContactName: "Asha"}, Immunization, day, day)
		if err != nil {
			t.Fatal(err)
		}
		if !utf8.ValidString(text) || !strings.Contains(text, want+" vaccination is due today") {
			t.Fatalf("%q came out as: %q", name, text)
		}
	}
}

func TestSnapshotSurvivesAPhoneChange(t *testing.T) {
	r, p, c := fixture(t, "2027-01-10")
	r.RecordEvent(EventInput{RecallID: c.ID, Type: EvPrepared, Channel: WhatsApp}, now, day)
	if _, err := r.PutPatient(PatientInput{ID: p.ID, Name: p.Name, Phone: "9000000009"}, now); err != nil {
		t.Fatal(err)
	}
	if got := r.mustRecall(c.ID).Events[0].Phone; got != "919845012345" {
		t.Fatalf("the record of where the message went changed to %s", got)
	}
}

func TestEraseRemovesEverythingAndIDsAreNotReused(t *testing.T) {
	r, p, _ := fixture(t, "2027-01-10")
	n, err := r.ErasePatient(p.ID)
	if err != nil || n != 1 || len(r.Recalls) != 0 || len(r.Patients) != 0 {
		t.Fatalf("erase: %d %v", n, err)
	}
	q, _ := r.PutPatient(PatientInput{Name: "New Person"}, now)
	if q.ID == p.ID {
		t.Fatal("an erased patient's ID was reused")
	}
}

func TestMissedCSV(t *testing.T) {
	r, _, _ := fixture(t, "2027-01-05")
	r.PutPatient(PatientInput{Name: "=HYPERLINK(1)", Phone: "9000000001"}, now)
	var buf bytes.Buffer
	if err := WriteMissedCSV(&buf, r.BoardOn(day)); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "2027-01-10,p1,Asha Rao,,98450 12345,follow-up visit,2027-01-05,5,none marked sent,WhatsApp,") {
		t.Fatalf("csv:\n%s", out)
	}
	if strings.Contains(out, "HbA1c") {
		t.Fatal("the reason went into the call list")
	}
	if cell("+91 98") != "'+91 98" || cell("=SUM(A1)") != "'=SUM(A1)" {
		t.Fatal("formula guard")
	}
}

func (r *Register) mustRecall(id string) *Recall {
	c, ok := r.Recall(id)
	if !ok {
		panic(id)
	}
	return c
}
