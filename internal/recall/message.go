package recall

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Compose writes the reminder text. It says who the clinic is, whose visit,
// what sort (the kind's words: "follow-up visit", "test") and the day. It
// never says the reason typed against the recall — "HbA1c, sugar high",
// "review after miscarriage" — because a message can be read on a lock screen
// or by whoever holds the phone, and the phone may not be the patient's.
func Compose(s Settings, p Patient, k Kind, due, today Date) (string, error) {
	clinic := strings.TrimSpace(s.ClinicName)
	if clinic == "" {
		return "", fmt.Errorf("put the clinic's name under Settings first: a reminder from an unnamed sender is not one a patient can trust")
	}
	to, whose := firstName(p.Name), "your"
	if c := strings.TrimSpace(p.ContactName); c != "" {
		to, whose = c, firstName(p.Name)+"'s"
	}
	var when string
	switch {
	case due.Before(today):
		when = fmt.Sprintf("%s %s was due on %s and we have not seen you for it yet.", capital(whose), k.Phrase(), due.Long())
	case due == today:
		when = fmt.Sprintf("%s %s is due today, %s.", capital(whose), k.Phrase(), due.Long())
	default:
		when = fmt.Sprintf("%s %s is due on %s.", capital(whose), k.Phrase(), due.Long())
	}
	book := "Please contact us to book a time."
	if ph := strings.TrimSpace(s.ClinicPhone); ph != "" {
		book = "Please call " + ph + " to book a time."
	}
	return fmt.Sprintf("Hello %s, this is %s. %s %s If you would rather not get these reminders, tell us and we will stop.", to, clinic, when, book), nil
}

func firstName(name string) string {
	f := strings.Fields(name)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// capital upper-cases the first letter, not the first byte: a name that
// starts with Ñ or is written in Devanagari must reach the parent intact.
func capital(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

// Link is the address that opens the clinic's own messaging app with the text
// typed in. Following it sends nothing: the person at the desk presses send,
// or does not.
func Link(c Channel, number, text string) string {
	// QueryEscape writes a space as "+", which some SMS apps show literally;
	// a real "+" is already %2B, so swapping is safe.
	enc := strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	switch c {
	case WhatsApp:
		return "https://wa.me/" + number + "?text=" + enc
	case SMS:
		// "?&body=" is the form both iOS and Android messaging apps read.
		return "sms:+" + number + "?&body=" + enc
	}
	return "tel:+" + number
}
