package fireext

import (
	"fmt"
	"strings"
)

// State is the verdict on one unit's one track. These are the only answers this
// tool gives, and the three that are not a due date are not failures of the
// tool: they are the answer.
//
// There is no state meaning "not due". An extinguisher with no interval
// configured reads StateNoInterval — "no interval set" — and that is the single
// most important behaviour in this program. A silent "not due" on a CO2 cylinder
// nobody has pressure-tested is the exact reading that gets a contractor sued,
// and it is the reading this tool refuses to produce.
type State string

const (
	// StateNoInterval: the operator's interval table has no line covering this
	// class, capacity and regime on this track. The tool does not know when the
	// unit is due and says so.
	StateNoInterval State = "noIntervalSet"
	// StateAmbiguous: two or more lines cover it. Also not an answer.
	StateAmbiguous State = "ambiguousInterval"
	// StateNoBasis: there is an interval, but no date to count it from — never
	// serviced, and neither a commissioning nor a manufacture date recorded.
	StateNoBasis State = "noBasisDate"
	// StateOverdue: past its due date, by a number of days this always names.
	StateOverdue State = "overdue"
	// StateDueSoon: inside the lead window, including the due date itself.
	StateDueSoon State = "dueSoon"
	// StateCurrent: in order on the date asked about.
	StateCurrent State = "current"
	// StateWithdrawn: out of service. Not counted as cover and not nagged about.
	StateWithdrawn State = "withdrawn"
	// StateDischarged: used or empty, and not refilled since. Not cover,
	// whatever its refill due date says.
	StateDischarged State = "discharged"
)

// Basis names which date a due date was counted from. Every verdict carries it,
// because "due 14 March 2027" means nothing without "counted from the refill on
// 14 March 2026".
type Basis string

const (
	BasisLastService  Basis = "lastService"
	BasisCommissioned Basis = "commissioned"
	BasisManufactured Basis = "manufactured"
	BasisNone         Basis = "none"
)

// DefaultLeadDays is how far ahead a due date starts showing amber.
//
// It is this tool's own convention and nothing else — no standard anywhere says
// an extinguisher must be flagged thirty days out. It is editable, it is labelled
// in the interface as the tool's own, and it changes only when a unit turns amber,
// never when it is due or overdue.
const DefaultLeadDays = 30

// MaxLeadDays caps the lead so a mistyped setting cannot turn the whole register
// amber for ever.
const MaxLeadDays = 365

// Verdict is the answer on one unit's one track, as of one day.
//
// It is deliberately verbose. Every field after State exists so the verdict can
// be read back on paper and audited: which interval was applied, out of which
// edition of which standard, whether anybody has confirmed that figure, which
// date it was counted from, and which field that date came from.
type Verdict struct {
	Tag   string      `json:"tag"`
	Kind  ServiceKind `json:"kind"`
	State State       `json:"state"`
	// Label is the sentence shown to the user. It is never a bare yes or no and
	// never the words "not due".
	Label  string `json:"label"`
	Colour string `json:"colour"`

	// DueOn is zero in every state that has no due date, and callers must read
	// State rather than testing DueOn.
	DueOn Date `json:"dueOn"`
	// DaysLeft is whole days from the day asked about to the due date: nought on
	// the due date itself and negative once it has gone by.
	DaysLeft int `json:"daysLeft"`
	// DaysOverdue is the positive count, set only when overdue, so no part of
	// the interface has to negate a number to print it.
	DaysOverdue int `json:"daysOverdue"`

	IntervalID     string `json:"intervalId"`
	IntervalMonths int    `json:"intervalMonths"`
	Standard       string `json:"standard"`
	Edition        string `json:"edition"`
	Clause         string `json:"clause"`
	// Unverified is true where the interval has been typed in but nobody has
	// confirmed it against the standard. It stamps reports DRAFT.
	Unverified bool `json:"unverified"`

	Basis      Basis  `json:"basis"`
	BasisDate  Date   `json:"basisDate"`
	BasisLabel string `json:"basisLabel"`
	// Rule is the full sentence naming the interval, its source and the date it
	// was computed from. One string, so no caller has to assemble it and leave
	// half of it out.
	Rule string `json:"rule"`
	// Problem is filled in instead of Rule where there is no due date: it says
	// loudly what is missing and what to do about it.
	Problem string `json:"problem"`
	// Candidates lists the overlapping interval lines when ambiguous.
	Candidates []string `json:"candidates"`
	// EarlyByDays is set where the last service was done before it was due,
	// because the next due date then falls earlier than the operator may expect.
	EarlyByDays int `json:"earlyByDays"`
}

// Configured reports whether the tool was able to work out a due date at all.
// Everything that is not configured is counted in its own category in the
// roll-up and is never added to the number in order.
func (v Verdict) Configured() bool {
	switch v.State {
	case StateOverdue, StateDueSoon, StateCurrent:
		return true
	default:
		return false
	}
}

// NeedsAction is the narrower question: is there something to go and do.
// Everything the tool cannot answer counts, because an unanswered question about
// a pressure vessel is work.
func (v Verdict) NeedsAction() bool {
	switch v.State {
	case StateOverdue, StateDueSoon, StateNoInterval, StateAmbiguous, StateNoBasis, StateDischarged:
		return true
	default:
		return false
	}
}

// rank orders a register worst-first. Withdrawn sits at the end because it is
// not a problem; discharged sits at the top because an empty extinguisher on a
// wall is worse than a late one.
func (v Verdict) rank() int {
	switch v.State {
	case StateDischarged:
		return 0
	case StateOverdue:
		return 1
	case StateAmbiguous:
		return 2
	case StateNoInterval:
		return 3
	case StateNoBasis:
		return 4
	case StateDueSoon:
		return 5
	case StateCurrent:
		return 6
	case StateWithdrawn:
		return 7
	default:
		return 8
	}
}

// DueVerdict is the whole engine, and the only place any of it is written.
//
// unit is the extinguisher, regime comes from its site, table is the operator's
// interval table, entries is that unit's whole service log including
// corrections, asOf is the day being asked about and leadDays is the amber
// window.
//
// The order of the answers matters and is the point of the function:
//
//  1. Out of service — nothing else is asked.
//  2. No interval line covers it → "no interval set". Not "not due".
//  3. Two lines cover it → ambiguous, naming both. Not resolved by order.
//  4. No date to count from → "no date to compute from". Not "not due".
//  5. Only now is there arithmetic, and the answer names the interval, the
//     edition of the standard it came out of, and the date it counted from.
//
// Discharge is checked after the due date is worked out rather than before,
// because a discharged unit still has a refill due date and the report should
// carry both facts.
func DueVerdict(unit Unit, regime Regime, kind ServiceKind, table []Interval, entries []ServiceEntry, asOf Date, leadDays int) Verdict {
	v := Verdict{Tag: unit.Tag, Kind: kind, Basis: BasisNone, Candidates: []string{}}
	if leadDays < 0 {
		leadDays = 0
	}
	if leadDays > MaxLeadDays {
		leadDays = MaxLeadDays
	}

	state := StateFrom(entries)
	if state.Withdrawn {
		v.State = StateWithdrawn
		v.Colour = "grey"
		v.Label = "withdrawn from service"
		v.Problem = fmt.Sprintf("Withdrawn on %s. It is not counted as cover at this site and no due date is tracked for it. A 'returned to service' entry puts it back.", state.WithdrawnOn)
		return v
	}

	match := MatchInterval(table, regime, unit.Type, kind, unit.Capacity)
	switch {
	case match.Ambiguous:
		v.State = StateAmbiguous
		v.Colour = "red"
		v.Label = "interval table disagrees with itself"
		for _, candidate := range match.Candidates {
			v.Candidates = append(v.Candidates, fmt.Sprintf("%s: %s, every %s, from %s",
				candidate.ID, candidate.BandLabel(), plural(candidate.Months, "month", "months"), candidate.SourceLabel()))
		}
		v.Problem = fmt.Sprintf("%d lines of your interval table cover a %s %s on the %s track. This tool will not pick one of them. Narrow the capacity bands so exactly one applies.",
			len(match.Candidates), unit.Capacity, unit.Type.Label(), kind.Label())
		return v
	case !match.Found:
		v.State = StateNoInterval
		v.Colour = "blue"
		v.Label = "no interval set"
		v.Problem = noIntervalProblem(unit, regime, kind)
		return v
	}

	line := match.Interval
	v.IntervalID = line.ID
	v.IntervalMonths = line.Months
	v.Standard = line.Standard
	v.Edition = line.Edition
	v.Clause = line.Clause
	v.Unverified = !line.Confirmed

	last, serviced := LastOf(entries, kind)
	switch {
	case serviced:
		v.Basis = BasisLastService
		v.BasisDate = last.ServicedOn
		v.BasisLabel = fmt.Sprintf("the %s recorded on %s", kind.Noun(), last.ServicedOn)
	case !unit.Commissioned.Zero():
		v.Basis = BasisCommissioned
		v.BasisDate = unit.Commissioned
		v.BasisLabel = fmt.Sprintf("commissioning on %s (never %s)", unit.Commissioned, pastTense(kind))
	case !unit.Manufactured.Zero():
		v.Basis = BasisManufactured
		v.BasisDate = unit.Manufactured
		v.BasisLabel = fmt.Sprintf("manufacture on %s (never %s, and no commissioning date recorded)", unit.Manufactured, pastTense(kind))
	default:
		v.State = StateNoBasis
		v.Colour = "blue"
		v.Label = "no date to compute from"
		v.Problem = fmt.Sprintf("There is an interval for this unit — every %s, from %s — but no %s has been recorded and neither a commissioning date nor a manufacture date is on the asset record. The due date cannot be worked out until one of the three is entered. That is a gap in the record, not a clean result for this unit.",
			plural(line.Months, "month", "months"), line.SourceLabel(), kind.Noun())
		return v
	}

	v.DueOn = AddMonths(v.BasisDate, line.Months)
	v.DaysLeft = DaysBetween(asOf, v.DueOn)
	v.Rule = fmt.Sprintf("Every %s from %s, giving %s. Interval read from %s%s.",
		plural(line.Months, "month", "months"), v.BasisLabel, v.DueOn, line.SourceLabel(), unverifiedSuffix(line))

	// A unit serviced before it was due has its next due date pulled forward,
	// which surprises an operator working off a yearly calendar. It is said out
	// loud rather than quietly applied.
	if serviced {
		if previous, ok := previousOf(entries, kind, last); ok {
			wasDue := AddMonths(previous.ServicedOn, line.Months)
			if last.ServicedOn.Before(wasDue) {
				v.EarlyByDays = DaysBetween(last.ServicedOn, wasDue)
				v.Rule += fmt.Sprintf(" Serviced %s early, so the next one falls earlier than a fixed anniversary would.", plural(v.EarlyByDays, "day", "days"))
			}
		}
	}

	switch {
	case v.DaysLeft < 0:
		v.State = StateOverdue
		v.DaysOverdue = -v.DaysLeft
		v.Colour = "red"
		v.Label = fmt.Sprintf("overdue by %s", plural(v.DaysOverdue, "day", "days"))
	case v.DaysLeft == 0:
		v.State = StateDueSoon
		v.Colour = "amber"
		v.Label = "due today"
	case v.DaysLeft <= leadDays:
		v.State = StateDueSoon
		v.Colour = "amber"
		v.Label = fmt.Sprintf("due in %s", plural(v.DaysLeft, "day", "days"))
	default:
		v.State = StateCurrent
		v.Colour = "green"
		v.Label = fmt.Sprintf("in order, %s to run", plural(v.DaysLeft, "day", "days"))
	}

	// Discharge overrides the colour and the headline but keeps the due date on
	// the record, because both facts are needed.
	if state.Discharged && kind == KindRefill {
		v.State = StateDischarged
		v.Colour = "red"
		v.Label = fmt.Sprintf("discharged on %s — not cover", state.DischargedOn)
		v.Problem = fmt.Sprintf("Recorded as discharged or empty on %s with no refill entered since. Whatever its refill due date says, this unit is not cover until a refill is recorded.", state.DischargedOn)
	}
	return v
}

// noIntervalProblem is the sentence behind "no interval set". It names what is
// missing precisely enough to be acted on, and it never softens into anything
// that could be read as a clean bill of health.
func noIntervalProblem(unit Unit, regime Regime, kind ServiceKind) string {
	what := unit.Type.Label()
	if !unit.Capacity.Zero() {
		what = unit.Capacity.String() + " " + what
	}
	problem := fmt.Sprintf("Your interval table has no %s line for a %s in %s, so this tool cannot say when this unit is due. That is a gap in your interval table, not a clean result for this unit.",
		kind.Noun(), what, regime.Country())
	if unit.Capacity.Zero() {
		problem += " This unit also has no capacity recorded, so a capacity-banded line could not have matched it either."
	}
	problem += " Add the interval from the standard you work to, with its edition, under Interval table."
	return problem
}

// unverifiedSuffix is appended to every rule sentence resting on a figure nobody
// has confirmed yet.
func unverifiedSuffix(line Interval) string {
	if line.Confirmed {
		return fmt.Sprintf(", confirmed by %s on %s", orSomebody(line.ConfirmedBy), line.ConfirmedOn)
	}
	return " — UNVERIFIED: nobody has confirmed this figure against the standard"
}

func orSomebody(name string) string {
	if strings.TrimSpace(name) == "" {
		return "an unnamed user of this tool"
	}
	return name
}

// pastTense reads better than the kind's own label inside a sentence about a
// unit that has never had one.
func pastTense(kind ServiceKind) string {
	switch kind {
	case KindRefill:
		return "refilled"
	case KindHydro:
		return "pressure-tested"
	default:
		return "serviced"
	}
}

// previousOf is the standing entry of a kind immediately before the given one,
// used only to tell whether a service was done early.
func previousOf(entries []ServiceEntry, kind ServiceKind, latest ServiceEntry) (ServiceEntry, bool) {
	var best ServiceEntry
	found := false
	for _, entry := range Effective(entries) {
		if entry.Kind != kind || entry.ID == latest.ID || entry.ServicedOn.Zero() {
			continue
		}
		if !entry.ServicedOn.Before(latest.ServicedOn) {
			continue
		}
		if !found || entry.ServicedOn.After(best.ServicedOn) {
			best, found = entry, true
		}
	}
	return best, found
}
