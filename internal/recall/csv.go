package recall

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
)

// MissedCSVName is fixed: a filename carries no patient name, no date of a
// visit, nothing that says what the list is about beyond its kind.
const MissedCSVName = "missed-recalls.csv"

// WriteMissedCSV writes the missed-recall call list. The clinical reason is
// left out on purpose: a call list travels further than the screen does, and
// the desk can read the reason in the tool.
func WriteMissedCSV(w io.Writer, b Board) error {
	cw := csv.NewWriter(w)
	rows := [][]string{{"as of", "ref", "patient", "contact", "phone", "kind", "was due", "days overdue", "reminder for this date", "may be contacted by", "look-alikes"}}
	for _, r := range b.Missed {
		reminder := "none marked sent"
		if r.State.Sent != nil {
			reminder = r.State.Sent.Channel.Label() + " on " + r.State.Sent.On.String()
		} else if len(r.State.Prepared) > 0 {
			reminder = "prepared, not marked sent"
		}
		var open []string
		for _, c := range r.Channels {
			if c.Allowed {
				open = append(open, c.Label)
			}
		}
		if len(open) == 0 {
			open = []string{"none recorded"}
		}
		var looks []string
		for _, l := range r.Lookalikes {
			looks = append(looks, l.Name+" ("+l.ID+", "+l.Why+")")
		}
		rows = append(rows, []string{b.Today.String(), r.PatientID, r.PatientName, r.ContactName, r.Phone, r.KindLabel,
			r.State.Due.String(), strconv.Itoa(r.Days), reminder, strings.Join(open, "; "), strings.Join(looks, "; ")})
	}
	for _, row := range rows {
		for i := range row {
			row[i] = cell(row[i])
		}
		if err := cw.Write(row); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// cell stops a spreadsheet from running a typed name or phone as a formula.
func cell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
