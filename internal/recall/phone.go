package recall

import (
	"fmt"
	"strings"
)

// Market is where the clinic is: it decides the dialling code for a number
// written in local form, and the data-protection law named on screen.
type Market string

const (
	India       Market = "IN"
	Philippines Market = "PH"
)

// ParseMarket reads IN or PH and nothing else.
func ParseMarket(raw string) (Market, error) {
	switch Market(strings.ToUpper(strings.TrimSpace(raw))) {
	case India:
		return India, nil
	case Philippines:
		return Philippines, nil
	}
	return "", fmt.Errorf("%q is not a market: use IN or PH", raw)
}

// Adjective is the country as a describing word: "an Indian mobile".
func (m Market) Adjective() string {
	if m == Philippines {
		return "a Philippine"
	}
	return "an Indian"
}

// Label is the country name.
func (m Market) Label() string {
	if m == Philippines {
		return "Philippines"
	}
	return "India"
}

// NormalisePhone turns a number as typed into the international digits a
// wa.me, sms: or tel: link needs, without the plus.
//
// A wrong number here is not a failed message, it is a stranger reading that
// somebody is due back at a clinic. So it refuses rather than guesses:
//   - India, local form: a 10-digit mobile starting 6, 7, 8 or 9, with or
//     without one trunk 0, or the same 10 digits after 91.
//   - Philippines, local form: a 10-digit mobile starting 9, with or without
//     the trunk 0 (09xx xxx xxxx), or the same 10 digits after 63.
//   - Anything else must be written with + (or 00) and its country code, and
//     is then taken as written if it is 8 to 15 digits.
//
// A landline is refused when its length gives it away. shortcut: an Indian
// city landline written with its trunk 0 (080 2345 6789) has exactly a
// mobile's shape and cannot be told apart; the screen shows the number beside
// every link so the desk can see it.
func NormalisePhone(raw string, market Market) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("no phone number recorded")
	}
	var b strings.Builder
	for _, r := range trimmed {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0, r == ' ', r == '-', r == '(', r == ')', r == '.':
		default:
			return "", fmt.Errorf("%q has a character that is not part of a phone number", raw)
		}
	}
	digits := b.String()
	explicit := strings.HasPrefix(trimmed, "+")
	if !explicit && strings.HasPrefix(digits, "00") {
		explicit, digits = true, digits[2:]
	}
	code, mobileStart := "91", "6789"
	if market == Philippines {
		code, mobileStart = "63", "9"
	}
	if explicit {
		if strings.HasPrefix(digits, code) {
			return checkMobile(raw, digits[len(code):], code, mobileStart, market)
		}
		if len(digits) < 8 || len(digits) > 15 {
			return "", fmt.Errorf("%q is not an international number: that is 8 to 15 digits after the +", raw)
		}
		return digits, nil
	}
	switch {
	case len(digits) == 11 && digits[0] == '0':
		return checkMobile(raw, digits[1:], code, mobileStart, market)
	case len(digits) == 10:
		return checkMobile(raw, digits, code, mobileStart, market)
	case len(digits) == 12 && strings.HasPrefix(digits, code):
		return checkMobile(raw, digits[2:], code, mobileStart, market)
	}
	return "", fmt.Errorf("%q is not %s mobile number this tool can read: it has %d digits; write it as a 10-digit mobile, or with + and the country code", raw, market.Adjective(), len(digits))
}

func checkMobile(raw, national, code, starts string, market Market) (string, error) {
	if len(national) != 10 || !strings.ContainsRune(starts, rune(national[0])) {
		return "", fmt.Errorf("%q is not %s mobile number: after +%s a mobile is 10 digits starting with %s", raw, market.Adjective(), code, strings.Join(strings.Split(starts, ""), ", "))
	}
	return code + national, nil
}
