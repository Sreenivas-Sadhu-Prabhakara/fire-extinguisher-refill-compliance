package fireext

import (
	"bytes"
	"encoding/csv"
	"strings"
	"testing"
)

// Every sheet this tool writes carries the layout's name and the disclosure in
// the file itself, so a sheet that has been emailed on still says it is not a
// prescribed form.
func TestEveryExportCarriesTheLayoutDisclosure(t *testing.T) {
	r := siteWithWork(t)
	rollup, err := r.Rollup("MLA-B", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}

	writers := map[string]func(*bytes.Buffer) error{
		"site report":     func(b *bytes.Buffer) error { return WriteSiteReportCSV(b, rollup, true) },
		"unit register":   func(b *bytes.Buffer) error { return WriteUnitRegisterCSV(b, r.Units) },
		"service history": func(b *bytes.Buffer) error { return WriteServiceHistoryCSV(b, r.AllEntries()) },
		"interval shape":  func(b *bytes.Buffer) error { return WriteIntervalShapeCSV(b) },
	}
	for name, write := range writers {
		var buf bytes.Buffer
		if err := write(&buf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		text := buf.String()
		if !strings.Contains(text, LayoutName) {
			t.Errorf("%s: does not carry the layout name", name)
		}
		if !strings.Contains(text, "THIS TOOL'S OWN WORKING LAYOUT") {
			t.Errorf("%s: does not disclose that the layout is this tool's own", name)
		}
		if !strings.Contains(text, "Check this sheet against the current prescribed form") {
			t.Errorf("%s: does not say to check it against the real form", name)
		}
		if _, err := csv.NewReader(strings.NewReader(text)).ReadAll(); err != nil {
			t.Errorf("%s: not readable as CSV: %v", name, err)
		}
	}
}

// A draft site report is stamped DRAFT in the file and says why. A sheet that
// rests on unconfirmed figures must not leave the tool looking final.
func TestDraftSiteReportIsStampedAndReasoned(t *testing.T) {
	r := siteWithWork(t)
	rollup, err := r.Rollup("MLA-B", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	if !rollup.Draft {
		t.Fatal("the fixture is not a draft; the test proves nothing")
	}
	var buf bytes.Buffer
	if err := WriteSiteReportCSV(&buf, rollup, true); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "DRAFT — NOT FOR ISSUE") {
		t.Error("a draft report is not stamped")
	}
	if !strings.Contains(text, "no interval set") {
		t.Error("the report does not say why it is a draft")
	}
	if !strings.Contains(text, "this tool certifies nothing") {
		t.Error("the report does not disclaim certification")
	}
}

// The row for a unit with no interval has no due date, no days and no source in
// it, and carries the problem instead. It must be impossible to read that row as
// a unit that is in order.
func TestNoIntervalRowCarriesNoDueDateAndAProblem(t *testing.T) {
	r := siteWithWork(t)
	rollup, err := r.Rollup("MLA-B", MustParseDate("2026-12-15"))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteSiteReportCSV(&buf, rollup, true); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	header := []string{}
	rows := map[string][]string{}
	for _, record := range records {
		if strings.HasPrefix(record[0], "#") {
			continue
		}
		if len(header) == 0 {
			header = record
			continue
		}
		rows[record[0]] = record
	}
	at := func(record []string, column string) string {
		for i, name := range header {
			if name == column && i < len(record) {
				return record[i]
			}
		}
		t.Fatalf("no column %q", column)
		return ""
	}

	co2 := rows["EXT-B"]
	if co2 == nil {
		t.Fatal("the CO2 unit is not in the report at all")
	}
	if got := at(co2, "refill_state"); got != string(StateNoInterval) {
		t.Errorf("refill_state = %q", got)
	}
	if got := at(co2, "refill_verdict"); got != "no interval set" {
		t.Errorf("refill_verdict = %q", got)
	}
	for _, column := range []string{"refill_due_on", "refill_days", "refill_interval_months", "refill_interval_source", "refill_interval_confirmed",
		"hydro_due_on", "hydro_days", "hydro_interval_months"} {
		if got := at(co2, column); got != "" {
			t.Errorf("%s = %q on a unit with no interval, want empty", column, got)
		}
	}
	if problem := at(co2, "problem"); !strings.Contains(problem, "cannot say when this unit is due") {
		t.Errorf("problem = %q", problem)
	}
	if got := at(co2, "counted_as"); got != string(StateNoInterval) {
		t.Errorf("counted_as = %q", got)
	}

	// The overdue unit carries its interval, its source and the date it was
	// computed from — the three things a verdict has to be able to show.
	powder := rows["EXT-A"]
	if got := at(powder, "refill_state"); got != string(StateOverdue) {
		t.Fatalf("refill_state = %q", got)
	}
	if got := at(powder, "refill_interval_months"); got != "12" {
		t.Errorf("refill_interval_months = %q", got)
	}
	if got := at(powder, "refill_interval_source"); !strings.Contains(got, "2024 revision") {
		t.Errorf("refill_interval_source = %q", got)
	}
	if got := at(powder, "refill_interval_confirmed"); got != "yes" {
		t.Errorf("refill_interval_confirmed = %q", got)
	}
	if got := at(powder, "refill_basis"); got != string(BasisLastService) {
		t.Errorf("refill_basis = %q", got)
	}
	if got := at(powder, "refill_computed_from"); got != "2025-06-01" {
		t.Errorf("refill_computed_from = %q", got)
	}
	// Overdue days are negative in the days column, so a spreadsheet sorting on
	// it puts the worst first rather than treating it as time remaining.
	if got := at(powder, "refill_days"); !strings.HasPrefix(got, "-") {
		t.Errorf("refill_days = %q on an overdue unit", got)
	}
	// And the unverified pressure-test track says so in its own column.
	if got := at(powder, "hydro_interval_confirmed"); got != "" {
		t.Errorf("hydro_interval_confirmed = %q; there is no hydro line for powder in this fixture", got)
	}
}

// The service history export keeps superseded entries and marks them, and keeps
// the asserted date and the recording timestamp in separate columns.
func TestServiceHistoryExportKeepsCorrectionsVisible(t *testing.T) {
	r := testRegister(t, "2026-12-15T10:30:00Z")
	addSite(t, r, "S1", India)
	addUnit(t, r, "EXT-1", "S1", TypeDryPowder, "6", "kg")
	first, _ := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-03-14")})
	fix, _ := r.Append(ServiceEntry{Tag: "EXT-1", Kind: KindRefill, ServicedOn: MustParseDate("2026-04-14"), Supersedes: first.ID})

	var buf bytes.Buffer
	if err := WriteServiceHistoryCSV(&buf, r.AllEntries()); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "superseded by "+fix.ID) {
		t.Error("the superseded entry is not marked")
	}
	if !strings.Contains(text, "2026-03-14") {
		t.Error("the superseded entry's asserted date was removed from the export")
	}
	if !strings.Contains(text, "2026-12-15T10:30:00Z") {
		t.Error("the recording timestamp is not in the export")
	}
	if !strings.Contains(text, "They are different fields on purpose") {
		t.Error("the export does not explain the two date columns")
	}
	if !strings.Contains(text, "276") {
		t.Error("the recording gap is not in the export")
	}
}

// The interval shape sheet describes the columns and contains no interval
// figure anywhere — the months column says what unit the figure goes in and
// never shows a number somebody could copy.
func TestIntervalShapeSheetContainsNoFigures(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteIntervalShapeCSV(&buf); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}

	columns := map[string]bool{}
	for _, record := range records {
		if strings.HasPrefix(record[0], "#") || record[0] == "column" {
			continue
		}
		columns[record[0]] = true
	}
	for _, want := range []string{"regime", "type", "kind", "months", "standard", "edition"} {
		if !columns[want] {
			t.Errorf("the shape sheet does not describe the %s column", want)
		}
	}
	if !strings.Contains(buf.String(), "ships no refill or pressure-test intervals, not even as an example") {
		t.Error("the shape sheet does not say why it is empty")
	}
	// The months row says the figure goes in months and gives no figure, other
	// than the arithmetic that explains the unit.
	for _, record := range records {
		if record[0] != "months" {
			continue
		}
		if !strings.Contains(record[2], "WHOLE MONTHS") {
			t.Errorf("the months row does not say what unit the figure goes in: %q", record[2])
		}
		if !strings.Contains(record[3], "holds no default") {
			t.Errorf("the months row does not say the tool holds no default: %q", record[3])
		}
	}
}

// The asset register goes out and comes back. A bad row is a warning naming its
// line and does not stop the file; a file whose columns are not ours is refused
// outright rather than read by position.
func TestUnitRegisterRoundTrip(t *testing.T) {
	r := siteWithWork(t)
	var buf bytes.Buffer
	if err := WriteUnitRegisterCSV(&buf, r.Units); err != nil {
		t.Fatal(err)
	}
	back, warnings, err := ReadUnitRegisterCSV(strings.NewReader(buf.String()))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings on our own export: %v", warnings)
	}
	if len(back) != len(r.Units) {
		t.Fatalf("read %d units, wrote %d", len(back), len(r.Units))
	}
	for i, got := range back {
		want := r.Units[i]
		if got.Tag != want.Tag || got.Type != want.Type || got.Capacity != want.Capacity || got.Location != want.Location {
			t.Errorf("unit %d round-tripped as %+v, want %+v", i, got, want)
		}
	}

	// A bad row warns and the rest comes in.
	mixed := "asset_tag,site_code,type,capacity,capacity_unit\nEXT-OK,MLA-B,co2,4.5,kg\nEXT-BAD,MLA-B,plasma,4.5,kg\n"
	units, warnings, err := ReadUnitRegisterCSV(strings.NewReader(mixed))
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 1 || units[0].Tag != "EXT-OK" {
		t.Fatalf("units = %+v", units)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "line 3") {
		t.Errorf("warnings = %v", warnings)
	}

	// Somebody else's spreadsheet is refused, not read positionally: reading it
	// by position would put manufacture dates into the commissioning field and
	// quietly change every due date in the system.
	if _, _, err := ReadUnitRegisterCSV(strings.NewReader("one,two,three\na,b,c\n")); err == nil {
		t.Fatal("a file with the wrong columns was read")
	}
	if _, _, err := ReadUnitRegisterCSV(strings.NewReader("# only a comment\n")); err == nil {
		t.Fatal("a file with no header was read")
	}
}

// Every column every sheet writes is declared in LayoutColumns, and the row the
// writer produces is the same width as the header it declared.
func TestLayoutColumnsMatchTheRowsWritten(t *testing.T) {
	r := siteWithWork(t)
	rollup, _ := r.Rollup("MLA-B", MustParseDate("2026-12-15"))
	var buf bytes.Buffer
	if err := WriteSiteReportCSV(&buf, rollup, true); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(buf.String())).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := len(LayoutColumns(ReportSiteCompliance))
	seen := 0
	for _, record := range records {
		if strings.HasPrefix(record[0], "#") {
			continue
		}
		if len(record) != want {
			t.Fatalf("a row has %d fields, the declared layout has %d: %v", len(record), want, record)
		}
		seen++
	}
	if seen != 1+len(rollup.Rows) {
		t.Errorf("wrote %d rows including the header, want %d", seen, 1+len(rollup.Rows))
	}
	if LayoutColumns("made up") != nil {
		t.Error("an undeclared report kind has columns")
	}
}
