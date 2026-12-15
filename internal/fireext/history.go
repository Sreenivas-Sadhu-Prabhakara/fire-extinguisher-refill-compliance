package fireext

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ServiceEntry is one line of the service history: the record that a thing was
// done to a particular extinguisher on a particular date.
//
// # This is the evidence, so it is append-only
//
// If a cylinder ruptures or fails to discharge, the contractor's defence is this
// record. A record that can be edited afterwards is not a defence — so this tool
// gives no edit path and no delete path for an entry, in the interface or in the
// API. A mistake is corrected by appending a new entry that names the one it
// supersedes, and both stay visible for ever.
//
// Two dates, and they are not the same date:
//
//   - ServicedOn is what the technician asserts: the day the work was done. It
//     is theirs, and a unit adopted into the tool with ten years of history
//     behind it needs to be able to assert old dates.
//   - RecordedAt is the clock on this machine when the entry was appended. It is
//     never accepted from a request and never settable. It is what makes a
//     back-dated assertion visible as one: an entry asserting work in March and
//     recorded in November says so on its face.
//
// The tool does not hide a gap between them and does not forbid one. It prints
// it.
type ServiceEntry struct {
	ID  string `json:"id"`
	Seq int    `json:"seq"`
	// Tag is the unit this entry is about.
	Tag  string      `json:"tag"`
	Kind ServiceKind `json:"kind"`
	// ServicedOn is the date asserted by whoever did the work.
	ServicedOn Date `json:"servicedOn"`
	// RecordedAt is this machine's clock when the entry was appended. Set by the
	// register, never by the caller.
	RecordedAt time.Time `json:"recordedAt"`
	Technician string    `json:"technician"`
	// Reference is the contractor's own service report, certificate or job
	// number for this piece of work — a pointer to the paper, not the paper.
	Reference string `json:"reference"`
	Notes     string `json:"notes"`
	// Supersedes is the ID of the entry this one corrects. It is the only way an
	// entry is ever changed.
	Supersedes string `json:"supersedes"`
	// SupersededBy is filled in on the older entry when a correction arrives.
	// The older entry is otherwise untouched and stays in the history.
	SupersededBy string `json:"supersededBy"`
}

// MaxForwardDays is nought: a service cannot be recorded as having happened on a
// day that has not arrived. The whole point of the asserted date is that it
// records work that was done.
const MaxForwardDays = 0

// validateAgainst checks one appended entry. asOf is this machine's today.
func (e ServiceEntry) validateAgainst(asOf Date) error {
	if _, err := ParseKind(string(e.Kind)); err != nil {
		return err
	}
	if !codePattern.MatchString(e.Tag) {
		return fmt.Errorf("%q is not an asset tag", e.Tag)
	}
	if e.Kind == KindVoid {
		if strings.TrimSpace(e.Supersedes) == "" {
			return fmt.Errorf("voiding an entry means naming the entry it voids")
		}
		// A void asserts nothing happened, so it carries no service date of its
		// own; the date it is recorded on is the fact.
		if !e.ServicedOn.Zero() {
			return fmt.Errorf("a void carries no service date: it says the entry it supersedes records work that was not done")
		}
		return nil
	}
	if e.ServicedOn.Zero() {
		return fmt.Errorf("a %s entry needs the date the work was done", e.Kind.Label())
	}
	if DaysBetween(asOf, e.ServicedOn) > MaxForwardDays {
		return fmt.Errorf("%s is in the future: a service entry records work that has been done, not work that is planned", e.ServicedOn)
	}
	return nil
}

// Superseded reports whether a correction has replaced this entry.
func (e ServiceEntry) Superseded() bool { return strings.TrimSpace(e.SupersededBy) != "" }

// RecordingGapDays is how many days after the asserted service date the entry was
// typed in. It is nought or negative for an entry recorded on the day, and it is
// printed next to any entry where it is large, because a two-hundred-day gap
// between the work and the record is a fact a reader of the evidence is entitled
// to see.
func (e ServiceEntry) RecordingGapDays() int {
	if e.ServicedOn.Zero() || e.RecordedAt.IsZero() {
		return 0
	}
	recorded := NewDate(e.RecordedAt.Year(), e.RecordedAt.Month(), e.RecordedAt.Day())
	return DaysBetween(e.ServicedOn, recorded)
}

// RecordingNote is the sentence the interface and the export print where the gap
// is worth naming.
func (e ServiceEntry) RecordingNote() string {
	if e.ServicedOn.Zero() {
		return ""
	}
	gap := e.RecordingGapDays()
	if gap <= 0 {
		return ""
	}
	return fmt.Sprintf("entered %s after the asserted service date", plural(gap, "day", "days"))
}

// History is the service log for one unit, newest first, corrections and all.
type History struct {
	Tag     string         `json:"tag"`
	Entries []ServiceEntry `json:"entries"`
}

// sortEntries puts a log in a stable reading order: newest asserted date first,
// then newest recorded, then by sequence so two entries on the same day never
// swap places between two reads.
func sortEntries(entries []ServiceEntry) {
	sort.SliceStable(entries, func(a, b int) bool {
		x, y := entries[a], entries[b]
		if !x.ServicedOn.Equal(y.ServicedOn) {
			return y.ServicedOn.Before(x.ServicedOn)
		}
		if !x.RecordedAt.Equal(y.RecordedAt) {
			return y.RecordedAt.Before(x.RecordedAt)
		}
		return x.Seq > y.Seq
	})
}

// Effective filters a log down to the entries that still stand: everything that
// has not been superseded by a correction, and no void entries, because a void
// asserts an absence rather than an event.
func Effective(entries []ServiceEntry) []ServiceEntry {
	out := make([]ServiceEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Superseded() || entry.Kind == KindVoid {
			continue
		}
		out = append(out, entry)
	}
	return out
}

// LastOf is the most recent standing entry of one kind for a unit, by asserted
// service date.
//
// It is the base of every due date, so the rule for ties matters: where two
// standing entries assert the same date, the one recorded later wins, because
// that is the later statement about the same day.
func LastOf(entries []ServiceEntry, kind ServiceKind) (ServiceEntry, bool) {
	var best ServiceEntry
	found := false
	for _, entry := range Effective(entries) {
		if entry.Kind != kind || entry.ServicedOn.Zero() {
			continue
		}
		if !found || entry.ServicedOn.After(best.ServicedOn) ||
			(entry.ServicedOn.Equal(best.ServicedOn) && entry.RecordedAt.After(best.RecordedAt)) {
			best, found = entry, true
		}
	}
	return best, found
}

// ServiceState is what the log says about a unit's availability, before any due
// date is worked out: discharged units and withdrawn units are not ordinary
// cases of "in order" or "overdue" and are never counted as either.
type ServiceState struct {
	Withdrawn    bool `json:"withdrawn"`
	WithdrawnOn  Date `json:"withdrawnOn"`
	Discharged   bool `json:"discharged"`
	DischargedOn Date `json:"dischargedOn"`
}

// StateFrom replays a unit's standing entries to work out whether it is in
// service and whether it is charged. Nothing is stored: both answers are derived
// from the log every time, so an appended correction changes them immediately
// and there is no stale flag anywhere to disagree with the evidence.
func StateFrom(entries []ServiceEntry) ServiceState {
	standing := Effective(entries)
	sortEntries(standing)

	var state ServiceState
	// Walk newest first and stop at the first entry that settles each question.
	for _, entry := range standing {
		switch entry.Kind {
		case KindWithdrawn:
			if !state.Withdrawn && state.WithdrawnOn.Zero() && !returnedAfter(standing, entry) {
				state.Withdrawn = true
				state.WithdrawnOn = entry.ServicedOn
			}
		case KindDischarged:
			if !state.Discharged && state.DischargedOn.Zero() && !refilledAfter(standing, entry) {
				state.Discharged = true
				state.DischargedOn = entry.ServicedOn
			}
		}
	}
	return state
}

// returnedAfter reports whether the unit was put back into service on or after a
// withdrawal.
func returnedAfter(standing []ServiceEntry, withdrawal ServiceEntry) bool {
	for _, entry := range standing {
		if entry.Kind != KindReturned {
			continue
		}
		if entry.ServicedOn.After(withdrawal.ServicedOn) ||
			(entry.ServicedOn.Equal(withdrawal.ServicedOn) && entry.RecordedAt.After(withdrawal.RecordedAt)) {
			return true
		}
	}
	return false
}

// refilledAfter reports whether a refill was recorded on or after a discharge. A
// refill on the same day counts: a unit used in the morning and recharged in the
// afternoon is cover again.
func refilledAfter(standing []ServiceEntry, discharge ServiceEntry) bool {
	for _, entry := range standing {
		if entry.Kind != KindRefill {
			continue
		}
		if entry.ServicedOn.After(discharge.ServicedOn) || entry.ServicedOn.Equal(discharge.ServicedOn) {
			return true
		}
	}
	return false
}
