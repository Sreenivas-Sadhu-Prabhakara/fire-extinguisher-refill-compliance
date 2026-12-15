package fireext

import "sort"

// UnitRow is one extinguisher on the board: the asset, both tracks' verdicts,
// and the worse of the two, which is how the unit is counted.
type UnitRow struct {
	Unit   Unit    `json:"unit"`
	Site   Site    `json:"site"`
	Refill Verdict `json:"refill"`
	Hydro  Verdict `json:"hydro"`
	// Worst is whichever track the unit is counted under. A unit whose refill is
	// current and whose pressure test is overdue is an overdue unit.
	Worst Verdict `json:"worst"`
	// Unverified is true where either track rests on an unconfirmed interval.
	Unverified bool `json:"unverified"`
	// Entries is how many standing service entries the unit has.
	Entries int `json:"entries"`
	// LastEntry is the asserted date of the most recent standing entry of any
	// kind, or zero where the unit has none.
	LastEntry Date `json:"lastEntry"`
}

// RowFor builds one row.
func RowFor(unit Unit, site Site, table []Interval, entries []ServiceEntry, asOf Date, leadDays int) UnitRow {
	row := UnitRow{
		Unit:   unit,
		Site:   site,
		Refill: DueVerdict(unit, site.Regime, KindRefill, table, entries, asOf, leadDays),
		Hydro:  DueVerdict(unit, site.Regime, KindHydro, table, entries, asOf, leadDays),
	}
	row.Worst = row.Refill
	if row.Hydro.rank() < row.Refill.rank() {
		row.Worst = row.Hydro
	}
	row.Unverified = row.Refill.Unverified || row.Hydro.Unverified
	for _, entry := range Effective(entries) {
		row.Entries++
		if entry.ServicedOn.After(row.LastEntry) {
			row.LastEntry = entry.ServicedOn
		}
	}
	return row
}

// Counts is the roll-up. Every state the tool can be in has its own number, and
// in particular the units it cannot say anything about are counted separately
// and are never added to InOrder.
//
// There is no "compliant" field here on purpose. InOrder means "this tool
// computed a due date from a recorded service and the date has not passed", and
// nothing more than that: it is not a statement that the site is compliant with
// anything, and a site can have every unit in order and still be short of
// extinguishers, mounted wrong, or unsigned.
type Counts struct {
	Units int `json:"units"`
	// Discharged, Overdue and DueSoon are work.
	Discharged int `json:"discharged"`
	Overdue    int `json:"overdue"`
	DueSoon    int `json:"dueSoon"`
	InOrder    int `json:"inOrder"`
	// NoIntervalSet, Ambiguous and NoBasisDate are the three ways this tool is
	// unable to give a due date. They are their own categories because folding
	// them into InOrder is the defect this whole tool exists to avoid.
	NoIntervalSet int `json:"noIntervalSet"`
	Ambiguous     int `json:"ambiguousInterval"`
	NoBasisDate   int `json:"noBasisDate"`
	// Unconfigured is the three above added together — the number the interface
	// puts in front of the operator as a category of its own.
	Unconfigured int `json:"unconfigured"`
	Withdrawn    int `json:"withdrawn"`
	// Unverified counts units whose verdict rests on an interval figure nobody
	// has confirmed against the standard yet.
	Unverified int `json:"unverified"`
	// RefillOverdue and HydroOverdue break the overdue figure down by track, so
	// a site with current refills and lapsed pressure tests reads as what it is.
	RefillOverdue int `json:"refillOverdue"`
	HydroOverdue  int `json:"hydroOverdue"`
	// RefillUnset and HydroUnset do the same for the units with no interval.
	RefillUnset int `json:"refillUnset"`
	HydroUnset  int `json:"hydroUnset"`
}

// Summarise counts rows by the state each unit is counted under.
func Summarise(rows []UnitRow) Counts {
	var c Counts
	for _, row := range rows {
		c.Units++
		if row.Unverified {
			c.Unverified++
		}
		switch row.Worst.State {
		case StateDischarged:
			c.Discharged++
		case StateOverdue:
			c.Overdue++
		case StateAmbiguous:
			c.Ambiguous++
		case StateNoInterval:
			c.NoIntervalSet++
		case StateNoBasis:
			c.NoBasisDate++
		case StateDueSoon:
			c.DueSoon++
		case StateCurrent:
			c.InOrder++
		case StateWithdrawn:
			c.Withdrawn++
		}
		if row.Refill.State == StateOverdue {
			c.RefillOverdue++
		}
		if row.Hydro.State == StateOverdue {
			c.HydroOverdue++
		}
		if row.Refill.State == StateNoInterval {
			c.RefillUnset++
		}
		if row.Hydro.State == StateNoInterval {
			c.HydroUnset++
		}
	}
	c.Unconfigured = c.NoIntervalSet + c.Ambiguous + c.NoBasisDate
	return c
}

// SiteRollup is one client site's board.
type SiteRollup struct {
	Site   Site      `json:"site"`
	AsOf   Date      `json:"asOf"`
	Counts Counts    `json:"counts"`
	Rows   []UnitRow `json:"rows"`
	// Headline is the one line the contractor reads before anything else. It
	// states the unanswerable units before the clean ones, every time.
	Headline string `json:"headline"`
	// Draft is true where anything on this site rests on an unconfirmed interval
	// or cannot be computed at all. A site report for a draft roll-up is stamped
	// DRAFT and says why.
	Draft bool `json:"draft"`
	// DraftReasons names each thing that makes it a draft.
	DraftReasons []string `json:"draftReasons"`
}

// SortRows orders a board worst first, then by the soonest due date, then by
// tag so two reads of the same data never differ.
func SortRows(rows []UnitRow) {
	sort.SliceStable(rows, func(a, b int) bool {
		x, y := rows[a], rows[b]
		if x.Worst.rank() != y.Worst.rank() {
			return x.Worst.rank() < y.Worst.rank()
		}
		if !x.Worst.DueOn.Equal(y.Worst.DueOn) {
			if x.Worst.DueOn.Zero() {
				return false
			}
			if y.Worst.DueOn.Zero() {
				return true
			}
			return x.Worst.DueOn.Before(y.Worst.DueOn)
		}
		if x.Site.Code != y.Site.Code {
			return x.Site.Code < y.Site.Code
		}
		return x.Unit.Tag < y.Unit.Tag
	})
}

// finish fills in the headline and the draft flags from the rows. It is called
// by the register once the rows are built.
//
// The order of the headline is the policy of this whole tool written out in one
// sentence: what cannot be answered is said before what is in order, so nobody
// reads a reassuring first clause and stops.
func (r *SiteRollup) finish() {
	c := r.Counts
	if r.Rows == nil {
		r.Rows = []UnitRow{}
	}
	r.DraftReasons = []string{}

	switch {
	case c.Units == 0:
		r.Headline = "No extinguishers on the register for this site."
	default:
		parts := []string{}
		if c.Discharged > 0 {
			parts = append(parts, plural(c.Discharged, "unit is discharged and not cover", "units are discharged and not cover"))
		}
		if c.Overdue > 0 {
			parts = append(parts, plural(c.Overdue, "unit is overdue", "units are overdue"))
		}
		if c.Unconfigured > 0 {
			parts = append(parts, plural(c.Unconfigured, "unit has no due date this tool can work out", "units have no due date this tool can work out"))
		}
		if c.DueSoon > 0 {
			parts = append(parts, plural(c.DueSoon, "unit is due soon", "units are due soon"))
		}
		if c.InOrder > 0 {
			parts = append(parts, plural(c.InOrder, "unit is in order", "units are in order"))
		}
		if c.Withdrawn > 0 {
			parts = append(parts, plural(c.Withdrawn, "unit is withdrawn from service", "units are withdrawn from service"))
		}
		r.Headline = plural(c.Units, "extinguisher", "extinguishers") + " on the register: " + joinWithAnd(parts) + "."
	}

	if c.NoIntervalSet > 0 {
		r.Draft = true
		r.DraftReasons = append(r.DraftReasons, plural(c.NoIntervalSet, "unit has no interval set", "units have no interval set")+" — this tool cannot say whether they are due")
	}
	if c.Ambiguous > 0 {
		r.Draft = true
		r.DraftReasons = append(r.DraftReasons, plural(c.Ambiguous, "unit is covered by overlapping interval lines", "units are covered by overlapping interval lines"))
	}
	if c.NoBasisDate > 0 {
		r.Draft = true
		r.DraftReasons = append(r.DraftReasons, plural(c.NoBasisDate, "unit has no service, commissioning or manufacture date to count from", "units have no service, commissioning or manufacture date to count from"))
	}
	if c.Unverified > 0 {
		r.Draft = true
		r.DraftReasons = append(r.DraftReasons, plural(c.Unverified, "unit rests on an interval figure nobody has confirmed against the standard", "units rest on interval figures nobody has confirmed against the standard"))
	}
}

// joinWithAnd reads the way a person would say the list.
func joinWithAnd(parts []string) string {
	switch len(parts) {
	case 0:
		return "nothing to report"
	case 1:
		return parts[0]
	case 2:
		return parts[0] + " and " + parts[1]
	default:
		out := ""
		for i, part := range parts[:len(parts)-1] {
			if i > 0 {
				out += ", "
			}
			out += part
		}
		return out + " and " + parts[len(parts)-1]
	}
}
