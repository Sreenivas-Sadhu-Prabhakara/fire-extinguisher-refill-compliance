package fireext

import (
	"fmt"
	"sort"
	"strings"
)

// ServiceKind is a thing that happens to an extinguisher and gets written down.
//
// Two of them drive a due date — a refill and a pressure test — and the rest are
// recorded because they are part of the evidence. A kind is never inferred: an
// inspection is not a refill, and ticking one has no effect on the other's due
// date.
type ServiceKind string

const (
	// KindRefill is a refill or recharge: the agent replaced and the unit
	// returned to its rated charge.
	KindRefill ServiceKind = "refill"
	// KindHydro is the hydrostatic pressure test of the shell.
	KindHydro ServiceKind = "hydro"
	// KindInspect is a visual or routine inspection. It is evidence that
	// somebody looked, and it does not reset either due date.
	KindInspect ServiceKind = "inspection"
	// KindDischarged records that the unit was used or lost its charge. Until a
	// refill is recorded after it, the unit is not cover and the tool says so.
	KindDischarged ServiceKind = "discharged"
	// KindWithdrawn takes a unit out of service — condemned, scrapped, removed.
	// It stops being counted for compliance and stops nagging.
	KindWithdrawn ServiceKind = "withdrawn"
	// KindReturned puts a withdrawn unit back into service.
	KindReturned ServiceKind = "returned"
	// KindVoid is the correction that says the entry it supersedes records
	// something that did not happen.
	KindVoid ServiceKind = "void"
)

// KindInfo describes one kind for the interface.
type KindInfo struct {
	Code     ServiceKind `json:"code"`
	Label    string      `json:"label"`
	Interval bool        `json:"drivesInterval"`
	Note     string      `json:"note"`
}

// AllKinds lists them in the order the interface shows them.
func AllKinds() []KindInfo {
	return []KindInfo{
		{KindRefill, "Refill / recharge", true, "Resets the refill due date for this unit."},
		{KindHydro, "Hydrostatic pressure test", true, "Resets the pressure-test due date for this unit."},
		{KindInspect, "Inspection", false, "Recorded as evidence. Resets nothing."},
		{KindDischarged, "Discharged / lost charge", false, "The unit is not cover until a refill is recorded after this date."},
		{KindWithdrawn, "Withdrawn from service", false, "Condemned, scrapped or removed. Stops being counted."},
		{KindReturned, "Returned to service", false, "Puts a withdrawn unit back on the register."},
		{KindVoid, "Void a previous entry", false, "A correction that says the superseded entry records something that did not happen."},
	}
}

// ParseKind reads a kind from a form or a CSV.
func ParseKind(raw string) (ServiceKind, error) {
	candidate := ServiceKind(strings.ToLower(strings.TrimSpace(raw)))
	for _, info := range AllKinds() {
		if info.Code == candidate {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%q is not a service kind this tool records", raw)
}

// Label is the human name of a kind.
func (k ServiceKind) Label() string {
	for _, info := range AllKinds() {
		if info.Code == k {
			return info.Label
		}
	}
	return string(k)
}

// Noun is the kind as it reads inside a sentence: "the refill recorded on
// 14 March", where Label() ("Refill / recharge") would not.
func (k ServiceKind) Noun() string {
	switch k {
	case KindRefill:
		return "refill"
	case KindHydro:
		return "pressure test"
	case KindInspect:
		return "inspection"
	case KindDischarged:
		return "discharge"
	case KindWithdrawn:
		return "withdrawal"
	case KindReturned:
		return "return to service"
	case KindVoid:
		return "void"
	default:
		return string(k)
	}
}

// DrivesInterval reports whether a kind has a due date of its own.
func (k ServiceKind) DrivesInterval() bool {
	return k == KindRefill || k == KindHydro
}

// IntervalKinds are the two tracks every unit is measured on.
func IntervalKinds() []ServiceKind { return []ServiceKind{KindRefill, KindHydro} }

// Interval is one line of the operator's own interval table: how often a class
// of extinguisher, in one regime, inside one capacity band, is refilled or
// pressure-tested — and, inseparably, the standard and the edition of it the
// contractor read that figure in.
//
// # Why this tool ships no intervals at all
//
// Refill and pressure-test intervals are specified by standards, they differ by
// extinguishing medium and sometimes by capacity, and they are not the same in
// India and the Philippines. They are also revised. A figure stated here from
// memory, or shipped as a seeded example, would be read off the screen by a
// technician in a stairwell and acted on — and a wrong interval on a CO2
// cylinder is not a paperwork error, it is a pressure vessel going past its test
// date or an extinguisher that will not discharge. So the table starts empty,
// not even with an example row, and the interface and the export show the shape
// it has to be filled in with instead. See IntervalShape.
//
// Confirmed is separate from being created on purpose. An interval the operator
// has typed in but not yet confirmed against the standard in front of them is
// carried through every verdict as unverified, and stamps every report DRAFT.
type Interval struct {
	ID     string      `json:"id"`
	Regime Regime      `json:"regime"`
	Type   ExtType     `json:"type"`
	Kind   ServiceKind `json:"kind"`
	// CapacityFrom and CapacityTo bound the band, inclusive at both ends. A
	// zero CapacityFrom means no lower bound and a zero CapacityTo no upper
	// bound; both zero means the line applies at any capacity.
	CapacityFrom Capacity `json:"capacityFrom"`
	CapacityTo   Capacity `json:"capacityTo"`
	Months       int      `json:"months"`
	// Standard and Edition are what the contractor read the figure in, and both
	// are required. "IS 2190" is not enough on its own: editions change the
	// numbers, so the edition is the point.
	Standard string `json:"standard"`
	Edition  string `json:"edition"`
	// Clause is the clause or table the figure sits in, in the contractor's own
	// words. It is theirs to fill in; this tool never puts one there.
	Clause string `json:"clause"`
	// Confirmed is set only by the explicit confirm step, never by a save.
	Confirmed   bool   `json:"confirmed"`
	ConfirmedBy string `json:"confirmedBy"`
	ConfirmedOn Date   `json:"confirmedOn"`
	NotedBy     string `json:"notedBy"`
	NotedOn     Date   `json:"notedOn"`
	Notes       string `json:"notes"`
}

// MaxIntervalMonths is forty years, which is past the working life of any
// cylinder. It exists to catch a figure typed in years into a months box the
// other way round, where 120 would quietly become a century.
const MaxIntervalMonths = 480

// Validate checks one interval line before it is saved.
func (i Interval) Validate() error {
	if _, err := ParseRegime(string(i.Regime)); err != nil {
		return err
	}
	if _, err := ParseType(string(i.Type)); err != nil {
		return err
	}
	kind, err := ParseKind(string(i.Kind))
	if err != nil {
		return err
	}
	if !kind.DrivesInterval() {
		return fmt.Errorf("%s has no interval of its own: an interval line is a refill or a hydrostatic test", kind.Label())
	}
	if i.Months < 1 {
		return fmt.Errorf("an interval of %d months is not an interval — give it in whole months, so three years is 36", i.Months)
	}
	if i.Months > MaxIntervalMonths {
		return fmt.Errorf("%d months is longer than this tool will accept (%d); the figure goes in as months, not years", i.Months, MaxIntervalMonths)
	}
	if strings.TrimSpace(i.Standard) == "" {
		return fmt.Errorf("an interval has to name the standard it was read from — this tool asserts none of its own")
	}
	if strings.TrimSpace(i.Edition) == "" {
		return fmt.Errorf("an interval has to name the edition or year of %s: editions change the figures, which is the whole point of recording it", strings.TrimSpace(i.Standard))
	}
	if err := i.validateBand(); err != nil {
		return err
	}
	return nil
}

func (i Interval) validateBand() error {
	from, to := i.CapacityFrom, i.CapacityTo
	if !from.Zero() {
		if _, err := ParseCapUnit(string(from.Unit)); err != nil {
			return fmt.Errorf("band lower bound: %w", err)
		}
		if from.Milli < 0 {
			return fmt.Errorf("a capacity band cannot start below nought")
		}
	}
	if !to.Zero() {
		if _, err := ParseCapUnit(string(to.Unit)); err != nil {
			return fmt.Errorf("band upper bound: %w", err)
		}
	}
	if !from.Zero() && !to.Zero() {
		if from.Unit != to.Unit {
			return fmt.Errorf("a band cannot run from %s to %s: mass and volume are not the same scale", from, to)
		}
		if to.Milli < from.Milli {
			return fmt.Errorf("the band ends at %s, below where it starts at %s", to, from)
		}
	}
	return nil
}

// BandUnit is the unit the band is written in, or "" where the line applies at
// any capacity.
func (i Interval) BandUnit() CapUnit {
	if !i.CapacityFrom.Zero() {
		return i.CapacityFrom.Unit
	}
	if !i.CapacityTo.Zero() {
		return i.CapacityTo.Unit
	}
	return ""
}

// BandLabel prints the band the way the interface shows it.
func (i Interval) BandLabel() string {
	switch {
	case i.CapacityFrom.Zero() && i.CapacityTo.Zero():
		return "any capacity"
	case i.CapacityFrom.Zero():
		return "up to and including " + i.CapacityTo.String()
	case i.CapacityTo.Zero():
		return i.CapacityFrom.String() + " and above"
	default:
		return i.CapacityFrom.String() + " to " + i.CapacityTo.String()
	}
}

// SourceLabel is the one line every verdict quotes: what was read, and out of
// which edition of what.
func (i Interval) SourceLabel() string {
	source := strings.TrimSpace(i.Standard) + " (" + strings.TrimSpace(i.Edition) + ")"
	if clause := strings.TrimSpace(i.Clause); clause != "" {
		source += ", " + clause
	}
	return source
}

// Covers reports whether this line applies to a unit of this class, capacity and
// regime. A band written in kilograms never catches a unit rated in litres.
func (i Interval) Covers(regime Regime, extType ExtType, kind ServiceKind, capacity Capacity) bool {
	if i.Regime != regime || i.Type != extType || i.Kind != kind {
		return false
	}
	bandUnit := i.BandUnit()
	if bandUnit == "" {
		return true
	}
	if capacity.Zero() {
		// The line is capacity-banded and the unit's capacity was never
		// recorded. It cannot be matched, and guessing it into the band is
		// exactly how a 2 kg CO2 cylinder ends up measured against a 9 kg rule.
		return false
	}
	if capacity.Unit != bandUnit {
		return false
	}
	if !i.CapacityFrom.Zero() && capacity.Milli < i.CapacityFrom.Milli {
		return false
	}
	if !i.CapacityTo.Zero() && capacity.Milli > i.CapacityTo.Milli {
		return false
	}
	return true
}

// IntervalKey is how an interval line gets its own id when the operator does not
// give one. It is stable across saves of the same line, which is what lets a
// verdict name the line it used.
func IntervalKey(regime Regime, extType ExtType, kind ServiceKind, from, to Capacity) string {
	return strings.Join([]string{
		string(regime), string(extType), string(kind),
		fmt.Sprintf("%d%s", from.Milli, from.Unit),
		fmt.Sprintf("%d%s", to.Milli, to.Unit),
	}, "/")
}

// Key is this line's natural key.
func (i Interval) Key() string {
	return IntervalKey(i.Regime, i.Type, i.Kind, i.CapacityFrom, i.CapacityTo)
}

// MatchResult is what the table says about one unit and one track. It is
// deliberately not a bare interval pointer: "no line covers this" and "two lines
// cover this" are both answers the engine has to carry through to the screen
// rather than resolve quietly.
type MatchResult struct {
	Found      bool       `json:"found"`
	Interval   Interval   `json:"interval"`
	Ambiguous  bool       `json:"ambiguous"`
	Candidates []Interval `json:"candidates"`
}

// MatchInterval finds the line covering a unit's track.
//
// Two lines covering the same unit is a real mistake an operator makes — a band
// of "up to 9 kg" and another of "4.5 kg and above" overlap — and the tool
// refuses to pick one. Overlapping bands come back as ambiguous and are reported
// as a problem with the table, not silently resolved by order.
func MatchInterval(table []Interval, regime Regime, extType ExtType, kind ServiceKind, capacity Capacity) MatchResult {
	var hits []Interval
	for _, line := range table {
		if line.Covers(regime, extType, kind, capacity) {
			hits = append(hits, line)
		}
	}
	switch len(hits) {
	case 0:
		return MatchResult{}
	case 1:
		return MatchResult{Found: true, Interval: hits[0]}
	default:
		sort.Slice(hits, func(a, b int) bool { return hits[a].ID < hits[b].ID })
		return MatchResult{Ambiguous: true, Candidates: hits}
	}
}

// ShapeField is one column of the interval table, as the interface and the
// export describe it to an operator who has to fill the table in.
type ShapeField struct {
	Column   string `json:"column"`
	Required bool   `json:"required"`
	Example  string `json:"example"`
	Meaning  string `json:"meaning"`
}

// IntervalShape is the required shape of the interval table — the answer to
// "what do I put in it?" that this tool gives instead of a seeded example file.
//
// The Example column describes the *form* of each field and never a plausible
// interval: the months column's example is the word that tells you it is months,
// not a number somebody could copy. A sibling tool in this catalog concluded
// that even an example data file is a fabrication vector, because operators copy
// the numbers out of it and ship them, and that conclusion is the reason this
// function exists at all.
func IntervalShape() []ShapeField {
	return []ShapeField{
		{"regime", true, "IN or PH", "Which market's rules this figure comes from. India and the Philippines are not the same regime and this tool never crosses them."},
		{"type", true, "one of: water, foam, dry-powder, co2, clean-agent, wet-chemical, other", "The extinguishing medium."},
		{"kind", true, "refill or hydro", "Whether this line is the refill cycle or the hydrostatic pressure-test cycle."},
		{"capacityFrom", false, "a number and a unit, or blank", "The bottom of the capacity band, inclusive. Blank means no lower bound."},
		{"capacityTo", false, "a number and a unit, or blank", "The top of the capacity band, inclusive. Blank means no upper bound. Leave both blank for a line that applies at any capacity."},
		{"capacityUnit", false, "kg or L", "The unit the band is written in. A band in kg never catches a unit rated in litres."},
		{"months", true, "the interval in WHOLE MONTHS — three years is 36", "How long the cycle runs. This tool holds no default and will not suggest one."},
		{"standard", true, "the name or number of the document you read it in", "Required. A figure with no source is a figure this tool will not hold."},
		{"edition", true, "the edition, year or revision of that document", "Required. Editions change the numbers, which is why the edition and not just the title is recorded."},
		{"clause", false, "the clause, table or page, in your own words", "Optional, and never filled in by this tool."},
		{"notedBy", false, "who read it", "Who typed the line in."},
		{"notedOn", false, "YYYY-MM-DD", "When they typed it in."},
		{"confirmed", false, "set by the confirm step, not by typing", "A line is unverified until somebody confirms it with the standard in front of them. Until then every verdict that rests on it is marked unverified and every report is stamped DRAFT."},
	}
}
