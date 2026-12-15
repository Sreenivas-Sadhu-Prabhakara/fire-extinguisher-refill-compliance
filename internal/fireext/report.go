// Package fireext — report.go is THE ONE FILE that defines every layout this
// tool emits.
//
// # Read this before changing anything in here
//
// A fire-safety contractor's service report, inspection tag and certificate of
// compliance have prescribed forms in both markets this tool serves. We could
// not source the prescribed field layout of any of them, and we are not going to
// invent one: a page that looks like a BFP or a municipal form, with columns in
// an order somebody made up, is worse than a plain spreadsheet, because the
// person holding it will file it.
//
// So every layout here is THIS TOOL'S OWN WORKING LAYOUT. It is named as such in
// this file, in the first line of every file it writes, in the interface beside
// every download button, in the README and on the documentation page. It is a
// working sheet for the contractor's own records and for a conversation with the
// client. It is not a return, not a certificate, not an FSIC application, and not
// a prescribed register.
//
// Keeping all of it in one file is deliberate. There is exactly one place to
// change when a real prescribed layout is sourced, and exactly one place to read
// to see every column this tool has ever claimed.
package fireext

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// LayoutName is stamped into every file this tool writes.
const LayoutName = "openmsme-fire-extinguisher-working-layout-v1"

// LayoutDisclosure is the sentence that goes with the layout everywhere it
// appears: in the file, in the interface, in the README, on the docs page. It is
// one constant so the four cannot drift apart.
const LayoutDisclosure = "THIS TOOL'S OWN WORKING LAYOUT — not a prescribed form. " +
	"The field layout of a service report, inspection tag or certificate of compliance is set by the authority that requires it. " +
	"This tool does not reproduce any of them and does not know what they are. " +
	"Check this sheet against the current prescribed form before filing it, submitting it, or giving it to a client as a compliance document."

// ReportKind names the sheets this tool writes.
type ReportKind string

const (
	ReportSiteCompliance ReportKind = "site-report"
	ReportUnitRegister   ReportKind = "unit-register"
	ReportServiceHistory ReportKind = "service-history"
	ReportIntervalShape  ReportKind = "interval-table-shape"
)

// LayoutColumns is every column of every sheet, in the order written. This is
// the single definition; the writers below read it, so a column cannot be added
// to a file without appearing here.
func LayoutColumns(kind ReportKind) []string {
	switch kind {
	case ReportSiteCompliance:
		return []string{
			"asset_tag", "site_code", "site_name", "client", "regime",
			"location", "type", "capacity", "capacity_unit", "serial",
			"manufactured", "commissioned",
			"refill_state", "refill_verdict", "refill_due_on", "refill_days", "refill_interval_months",
			"refill_interval_source", "refill_interval_confirmed", "refill_computed_from", "refill_basis",
			"hydro_state", "hydro_verdict", "hydro_due_on", "hydro_days", "hydro_interval_months",
			"hydro_interval_source", "hydro_interval_confirmed", "hydro_computed_from", "hydro_basis",
			"counted_as", "problem",
		}
	case ReportUnitRegister:
		return []string{
			"asset_tag", "site_code", "type", "capacity", "capacity_unit",
			"serial", "maker", "location", "manufactured", "commissioned", "notes",
		}
	case ReportServiceHistory:
		return []string{
			"entry_id", "seq", "asset_tag", "kind",
			"serviced_on_asserted", "recorded_at_clock", "recording_gap_days",
			"technician", "reference", "supersedes", "superseded_by", "standing", "notes",
		}
	case ReportIntervalShape:
		return []string{"column", "required", "what_goes_in_it", "meaning"}
	default:
		return nil
	}
}

// writeDisclosureHeader puts the layout's name and the disclosure into the file
// itself, above the column names, so a sheet that has been emailed on to
// somebody still carries it.
//
// Each line is padded out to the width of the column header. That is not
// decoration: a CSV whose records are not all the same width is refused by a
// strict reader — Go's own csv.Reader among them — and a contractor who feeds
// one of these sheets into anything else should not get a parse error for their
// trouble.
func writeDisclosureHeader(w *csv.Writer, kind ReportKind, extra ...string) error {
	width := len(LayoutColumns(kind))
	rows := [][]string{
		{"# " + LayoutName, string(kind)},
		{"# " + LayoutDisclosure},
	}
	for _, line := range extra {
		rows = append(rows, []string{"# " + line})
	}
	for _, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		if err := w.Write(row); err != nil {
			return err
		}
	}
	return nil
}

// WriteSiteReportCSV writes a site's roll-up.
//
// Every row carries, for both tracks, the interval applied, the edition of the
// standard it was read from, whether anybody has confirmed it, and the date the
// due date was counted from. A row whose state is noIntervalSet has those columns
// empty and the problem column filled in — it never reads as a row that is in
// order.
func WriteSiteReportCSV(w io.Writer, rollup SiteRollup, draftReasons bool) error {
	out := csv.NewWriter(w)
	extra := []string{
		fmt.Sprintf("Site %s (%s), as at %s. %s", rollup.Site.Code, rollup.Site.Name, rollup.AsOf, rollup.Headline),
	}
	if rollup.Draft {
		extra = append(extra, "DRAFT — NOT FOR ISSUE. This sheet rests on figures or records that are incomplete:")
		if draftReasons {
			for _, reason := range rollup.DraftReasons {
				extra = append(extra, "  - "+reason)
			}
		}
	}
	extra = append(extra,
		"A due date here is this tool's arithmetic on an interval YOU recorded, from a date YOUR records assert.",
		"It is not a statement that this site complies with any fire code, and this tool certifies nothing.")

	if err := writeDisclosureHeader(out, ReportSiteCompliance, extra...); err != nil {
		return err
	}
	if err := out.Write(LayoutColumns(ReportSiteCompliance)); err != nil {
		return err
	}
	for _, row := range rollup.Rows {
		record := []string{
			row.Unit.Tag, row.Site.Code, row.Site.Name, row.Site.Client, string(row.Site.Regime),
			row.Unit.Location, string(row.Unit.Type), capacityAmount(row.Unit.Capacity), string(row.Unit.Capacity.Unit), row.Unit.Serial,
			row.Unit.Manufactured.String(), row.Unit.Commissioned.String(),
		}
		record = append(record, verdictColumns(row.Refill)...)
		record = append(record, verdictColumns(row.Hydro)...)
		record = append(record, string(row.Worst.State), worstProblem(row))
		if err := out.Write(record); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// verdictColumns is the ten columns one track contributes. Written once and used
// for both tracks, so refill and hydro can never drift into different shapes.
func verdictColumns(v Verdict) []string {
	source := ""
	if v.Standard != "" {
		source = strings.TrimSpace(v.Standard) + " (" + strings.TrimSpace(v.Edition) + ")"
		if v.Clause != "" {
			source += ", " + v.Clause
		}
	}
	confirmed := ""
	if v.IntervalID != "" {
		confirmed = "no — UNVERIFIED"
		if !v.Unverified {
			confirmed = "yes"
		}
	}
	months := ""
	if v.IntervalMonths > 0 {
		months = strconv.Itoa(v.IntervalMonths)
	}
	days := ""
	switch v.State {
	case StateOverdue:
		days = strconv.Itoa(-v.DaysOverdue)
	case StateDueSoon, StateCurrent, StateDischarged:
		days = strconv.Itoa(v.DaysLeft)
	}
	return []string{
		string(v.State), v.Label, v.DueOn.String(), days, months,
		source, confirmed, v.BasisDate.String(), string(v.Basis),
	}
}

func worstProblem(row UnitRow) string {
	parts := []string{}
	for _, v := range []Verdict{row.Refill, row.Hydro} {
		if strings.TrimSpace(v.Problem) != "" {
			parts = append(parts, strings.ToUpper(string(v.Kind))+": "+v.Problem)
		}
	}
	return strings.Join(parts, " | ")
}

// capacityAmount prints the number without its unit, for a column that has its
// own unit column beside it.
func capacityAmount(c Capacity) string {
	if c.Zero() {
		return ""
	}
	return strings.TrimSuffix(c.String(), " "+string(c.Unit))
}

// WriteUnitRegisterCSV writes the asset register, and is the shape
// ReadUnitRegisterCSV reads back, so a contractor can take the register out to a
// spreadsheet, add two hundred cylinders and bring it back.
func WriteUnitRegisterCSV(w io.Writer, units []Unit) error {
	out := csv.NewWriter(w)
	if err := writeDisclosureHeader(out, ReportUnitRegister,
		"The asset register. Import reads this same shape: lines beginning # are ignored.",
		"capacity is a decimal number and capacity_unit is kg or L. Dates are YYYY-MM-DD."); err != nil {
		return err
	}
	if err := out.Write(LayoutColumns(ReportUnitRegister)); err != nil {
		return err
	}
	for _, u := range units {
		if err := out.Write([]string{
			u.Tag, u.SiteCode, string(u.Type), capacityAmount(u.Capacity), string(u.Capacity.Unit),
			u.Serial, u.Maker, u.Location, u.Manufactured.String(), u.Commissioned.String(), u.Notes,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// ReadUnitRegisterCSV reads the asset register back.
//
// A bad row is reported as a warning naming its line number and is not imported;
// the rest of the file still comes in. A file whose header does not carry the
// columns is refused outright rather than being read positionally, because a
// register read with its columns one place out would put manufacture dates in the
// commissioning field and quietly change every due date in the system.
func ReadUnitRegisterCSV(r io.Reader) ([]Unit, []string, error) {
	in := csv.NewReader(r)
	in.FieldsPerRecord = -1
	in.TrimLeadingSpace = true
	records, err := in.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("that file is not readable as CSV: %w", err)
	}

	want := LayoutColumns(ReportUnitRegister)
	index := map[string]int{}
	var warnings []string
	units := []Unit{}
	headerAt := -1

	for lineNo, record := range records {
		if len(record) == 0 || strings.HasPrefix(strings.TrimSpace(record[0]), "#") {
			continue
		}
		if headerAt < 0 {
			for position, name := range record {
				index[strings.ToLower(strings.TrimSpace(name))] = position
			}
			missing := []string{}
			for _, name := range want[:5] {
				if _, ok := index[name]; !ok {
					missing = append(missing, name)
				}
			}
			if len(missing) > 0 {
				return nil, nil, fmt.Errorf("that file has no %s column — it is not an asset register written by this tool, and reading it by position would put dates in the wrong fields", strings.Join(missing, ", "))
			}
			headerAt = lineNo
			continue
		}
		unit, err := unitFromRecord(record, index)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("line %d: %v", lineNo+1, err))
			continue
		}
		units = append(units, unit)
	}
	if headerAt < 0 {
		return nil, nil, fmt.Errorf("that file has no header row naming the columns")
	}
	return units, warnings, nil
}

func unitFromRecord(record []string, index map[string]int) (Unit, error) {
	at := func(name string) string {
		position, ok := index[name]
		if !ok || position >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[position])
	}
	extType, err := ParseType(at("type"))
	if err != nil {
		return Unit{}, err
	}
	capacity, err := ParseCapacity(at("capacity"), at("capacity_unit"))
	if err != nil {
		return Unit{}, err
	}
	manufactured, err := ParseDate(at("manufactured"))
	if err != nil {
		return Unit{}, fmt.Errorf("manufactured: %w", err)
	}
	commissioned, err := ParseDate(at("commissioned"))
	if err != nil {
		return Unit{}, fmt.Errorf("commissioned: %w", err)
	}
	unit := Unit{
		Tag: at("asset_tag"), SiteCode: at("site_code"), Type: extType, Capacity: capacity,
		Serial: at("serial"), Maker: at("maker"), Location: at("location"),
		Manufactured: manufactured, Commissioned: commissioned, Notes: at("notes"),
	}
	if err := unit.Validate(); err != nil {
		return Unit{}, err
	}
	return unit, nil
}

// WriteServiceHistoryCSV writes the service log for export. It writes
// superseded entries too, marked, because taking them out would make the export a
// different record from the one the tool holds.
func WriteServiceHistoryCSV(w io.Writer, entries []ServiceEntry) error {
	out := csv.NewWriter(w)
	if err := writeDisclosureHeader(out, ReportServiceHistory,
		"Append-only. Corrections appear as their own entries naming what they supersede; superseded entries are kept and marked.",
		"serviced_on_asserted is the date the technician asserts. recorded_at_clock is this machine's clock when it was typed in. They are different fields on purpose."); err != nil {
		return err
	}
	if err := out.Write(LayoutColumns(ReportServiceHistory)); err != nil {
		return err
	}
	for _, e := range entries {
		standing := "standing"
		if e.Superseded() {
			standing = "superseded by " + e.SupersededBy
		}
		recorded := ""
		if !e.RecordedAt.IsZero() {
			recorded = e.RecordedAt.Format("2006-01-02T15:04:05Z07:00")
		}
		gap := ""
		if !e.ServicedOn.Zero() && !e.RecordedAt.IsZero() {
			gap = strconv.Itoa(e.RecordingGapDays())
		}
		if err := out.Write([]string{
			e.ID, strconv.Itoa(e.Seq), e.Tag, string(e.Kind),
			e.ServicedOn.String(), recorded, gap,
			e.Technician, e.Reference, e.Supersedes, e.SupersededBy, standing, e.Notes,
		}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

// WriteIntervalShapeCSV writes the shape of the interval table — the columns and
// what goes in them — and no data.
//
// This is what the tool gives instead of a seeded example file. A sibling tool in
// this catalog found that an example interval file is a fabrication vector,
// because operators copy the numbers out of it, so the months column here
// describes the units the figure goes in and never shows a figure.
func WriteIntervalShapeCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	if err := writeDisclosureHeader(out, ReportIntervalShape,
		"The SHAPE of the interval table, with no data in it.",
		"This tool ships no refill or pressure-test intervals, not even as an example. They are specified by standards, they differ by",
		"extinguishing medium and capacity, they differ between India and the Philippines, and they are revised. Read them out of the",
		"edition of the standard you work to and enter them with that edition recorded against each line."); err != nil {
		return err
	}
	if err := out.Write(LayoutColumns(ReportIntervalShape)); err != nil {
		return err
	}
	for _, field := range IntervalShape() {
		required := "optional"
		if field.Required {
			required = "REQUIRED"
		}
		if err := out.Write([]string{field.Column, required, field.Example, field.Meaning}); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}
