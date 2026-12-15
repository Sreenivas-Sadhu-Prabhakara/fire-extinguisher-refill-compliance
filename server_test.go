package main

import (
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/fire-extinguisher-refill-compliance/internal/fireext"
)

func testServer(t *testing.T) (*Server, *Store) {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatal(err)
	}
	return NewServer(store, os.DirFS(t.TempDir())), store
}

func call(t *testing.T, s *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func mustCall(t *testing.T, s *Server, method, target string, body any) map[string]any {
	t.Helper()
	rec := call(t, s, method, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	return out
}

// seed puts one site and two units in: a powder unit with a confirmed interval
// and a service, and a CO2 cylinder nothing covers.
func seed(t *testing.T, s *Server) {
	t.Helper()
	mustCall(t, s, "PUT", "/api/site", map[string]any{
		"code": "MLA-B", "name": "Tower B", "client": "Acme", "regime": "PH",
		"contact": "+63 917 555 0100", "contactName": "Ms Reyes",
	})
	mustCall(t, s, "PUT", "/api/unit", map[string]any{
		"tag": "EXT-A", "siteCode": "MLA-B", "type": "dry-powder",
		"capacity": map[string]any{"milli": 6000, "unit": "kg"}, "location": "lobby",
	})
	mustCall(t, s, "PUT", "/api/unit", map[string]any{
		"tag": "EXT-B", "siteCode": "MLA-B", "type": "co2",
		"capacity": map[string]any{"milli": 4500, "unit": "kg"}, "location": "switch room",
		"commissioned": "2015-01-01",
	})
	line := mustCall(t, s, "PUT", "/api/interval", map[string]any{
		"regime": "PH", "type": "dry-powder", "kind": "refill", "months": 12,
		"standard": "the standard the contractor works to", "edition": "2024 revision",
	})
	mustCall(t, s, "POST", "/api/interval/confirm", map[string]any{"id": line["id"], "by": "M. Santos"})
	mustCall(t, s, "POST", "/api/service", map[string]any{
		"tag": "EXT-A", "kind": "refill", "servicedOn": "2025-06-01", "technician": "M. Santos",
	})
}

// There is no route that edits or deletes a service entry. This is the test that
// keeps it that way: if somebody adds one, it fails.
func TestNoRouteEditsOrDeletesTheServiceHistory(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	for _, method := range []string{"PUT", "DELETE", "PATCH"} {
		rec := call(t, s, method, "/api/service?id=e-000001", map[string]any{"servicedOn": "2020-01-01"})
		if rec.Code == http.StatusOK {
			t.Fatalf("%s /api/service was handled; the service history must be append-only at the edge too", method)
		}
	}
	// And the append route cannot be used to dictate the recording timestamp or
	// the id: the request shape has no field for either, so sending one is
	// refused outright rather than ignored.
	rec := call(t, s, "POST", "/api/service", map[string]any{
		"tag": "EXT-A", "kind": "refill", "servicedOn": "2026-01-01", "recordedAt": "2020-01-01T00:00:00Z",
	})
	if rec.Code == http.StatusOK {
		t.Fatal("a caller set the recording timestamp through the API")
	}
	if !strings.Contains(rec.Body.String(), "recordedAt") {
		t.Errorf("the refusal does not name the offending field: %s", rec.Body.String())
	}
}

// Through the API, a unit with no interval reads "no interval set" with no due
// date on it. This is the behaviour the whole tool exists for, checked at the
// edge as well as in the engine.
func TestAPINoIntervalSet(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	out := mustCall(t, s, "GET", "/api/unit?tag=EXT-B&asOf=2026-12-15", nil)
	row := out["row"].(map[string]any)
	refill := row["refill"].(map[string]any)

	if refill["state"] != "noIntervalSet" {
		t.Fatalf("state = %v", refill["state"])
	}
	if refill["label"] != "no interval set" {
		t.Errorf("label = %v", refill["label"])
	}
	if refill["dueOn"] != "" {
		t.Errorf("dueOn = %v", refill["dueOn"])
	}
	if refill["daysLeft"].(float64) != 0 || refill["daysOverdue"].(float64) != 0 {
		t.Errorf("a unit with no interval carries days: %v", refill)
	}
	problem, _ := refill["problem"].(string)
	if !strings.Contains(problem, "cannot say when this unit is due") {
		t.Errorf("problem = %q", problem)
	}
	if strings.Contains(strings.ToLower(problem), "not due") {
		t.Errorf("problem reads as not due: %q", problem)
	}
}

// The site roll-up counts the unanswerable unit in its own category, is a draft
// because of it, and says so.
func TestAPISiteRollupKeepsUnconfiguredVisible(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	out := mustCall(t, s, "GET", "/api/site?site=MLA-B&asOf=2026-12-15", nil)
	counts := out["counts"].(map[string]any)
	if counts["noIntervalSet"].(float64) != 1 {
		t.Errorf("noIntervalSet = %v", counts["noIntervalSet"])
	}
	if counts["unconfigured"].(float64) != 1 {
		t.Errorf("unconfigured = %v", counts["unconfigured"])
	}
	if counts["inOrder"].(float64) != 0 {
		t.Errorf("inOrder = %v; the powder unit is overdue and the CO2 unit is unanswerable", counts["inOrder"])
	}
	if out["draft"] != true {
		t.Error("the roll-up is not a draft")
	}
	headline, _ := out["headline"].(string)
	if !strings.Contains(headline, "no due date this tool can work out") {
		t.Errorf("headline = %q", headline)
	}
}

// An unknown site is a 404 with a message, never an empty board that reads as a
// site with nothing wrong with it.
func TestAPIUnknownSiteIs404(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	for _, target := range []string{"/api/site?site=nope", "/api/unit?tag=nope", "/api/site-report.csv?site=nope"} {
		rec := call(t, s, "GET", target, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d %s", target, rec.Code, rec.Body.String())
		}
	}
	// No site at all is a bad request naming what is missing, not an empty 200.
	if rec := call(t, s, "GET", "/api/site", nil); rec.Code == http.StatusOK {
		t.Error("GET /api/site with no site returned a board")
	}
}

// A unit that has service history cannot be deleted through the API either, and
// the refusal is a conflict rather than a not-found: the row exists and the tool
// is declining to destroy its evidence.
func TestAPIUnitWithHistoryCannotBeDeleted(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	rec := call(t, s, "DELETE", "/api/unit?tag=EXT-A", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "withdrawn from service") {
		t.Errorf("body = %s", rec.Body.String())
	}
	// The unit with no history can go.
	if rec := call(t, s, "DELETE", "/api/unit?tag=EXT-B", nil); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
}

// An interval cannot be confirmed by saving it, and the API cannot forge the
// confirmation either.
func TestAPISaveCannotConfirmAnInterval(t *testing.T) {
	s, _ := testServer(t)
	out := mustCall(t, s, "PUT", "/api/interval", map[string]any{
		"regime": "IN", "type": "co2", "kind": "hydro", "months": 60,
		"standard": "IS 2190", "edition": "the edition the contractor holds",
		"confirmed": true, "confirmedBy": "nobody",
	})
	if out["confirmed"] != false {
		t.Fatalf("a save confirmed the figure: %v", out)
	}
	if out["confirmedBy"] != "" {
		t.Errorf("confirmedBy = %v", out["confirmedBy"])
	}
	// An interval with no edition is refused.
	rec := call(t, s, "PUT", "/api/interval", map[string]any{
		"regime": "IN", "type": "co2", "kind": "hydro", "months": 60, "standard": "IS 2190",
	})
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "edition") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// Reminders are prepared and never sent. Confirming is one-way.
func TestAPIReminderPreparedThenConfirmed(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	prepared := mustCall(t, s, "POST", "/api/reminder", map[string]any{
		"site": "MLA-B", "asOf": "2026-12-15", "by": "M. Santos",
	})
	if prepared["sentConfirmedAt"] != nil {
		t.Fatal("a prepared reminder came back marked sent")
	}
	link, _ := prepared["whatsAppLink"].(string)
	if !strings.HasPrefix(link, "https://wa.me/639175550100?text=") {
		t.Errorf("whatsAppLink = %q", link)
	}
	text, _ := prepared["text"].(string)
	if !strings.Contains(text, "no interval set") {
		t.Errorf("the message does not carry the unanswerable unit:\n%s", text)
	}

	id := prepared["id"].(string)
	sent := mustCall(t, s, "POST", "/api/reminder/sent", map[string]any{"id": id, "by": "M. Santos", "via": "whatsapp"})
	if sent["sentConfirmedAt"] == nil {
		t.Fatal("confirming did not record it")
	}
	rec := call(t, s, "POST", "/api/reminder/sent", map[string]any{"id": id, "by": "someone else", "via": "sms"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("a reminder was marked sent twice: %d %s", rec.Code, rec.Body.String())
	}
}

// The printed tag is drawn by the tool itself, in both formats, and carries the
// asset tag rather than a web address.
func TestAPIQRCode(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	rec := call(t, s, "GET", "/api/qr?tag=EXT-A", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
		t.Errorf("content type = %q", got)
	}
	if !strings.HasPrefix(rec.Body.String(), "<svg") {
		t.Errorf("body = %.60s", rec.Body.String())
	}

	rec = call(t, s, "GET", "/api/qr?tag=EXT-A&format=png&scale=4", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if _, err := png.Decode(strings.NewReader(rec.Body.String())); err != nil {
		t.Fatalf("the png does not decode: %v", err)
	}
	if rec := call(t, s, "GET", "/api/qr?tag=nope", nil); rec.Code != http.StatusNotFound {
		t.Errorf("a tag that is not on the register drew a code: %d", rec.Code)
	}
	if rec := call(t, s, "GET", "/api/qr?tag=EXT-A&format=png&scale=0", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("scale 0 was accepted: %d", rec.Code)
	}
}

// A scanned payload resolves to a tag. A payload from somewhere else and a tag
// that is not on the register are two different answers, and neither is silence.
func TestAPILookupDistinguishesItsFailures(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	out := mustCall(t, s, "GET", "/api/lookup?payload=fxq1%3AEXT-A", nil)
	if out["tag"] != "EXT-A" {
		t.Fatalf("tag = %v", out["tag"])
	}
	rec := call(t, s, "GET", "/api/lookup?payload=fxq1%3AEXT-ZZZ", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "no extinguisher with that tag") {
		t.Errorf("unknown tag: %d %s", rec.Code, rec.Body.String())
	}
	rec = call(t, s, "GET", "/api/lookup?payload=https%3A%2F%2Fexample.test%2FEXT-A", nil)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "not a tag from this register") {
		t.Errorf("foreign payload: %d %s", rec.Code, rec.Body.String())
	}
}

// Every export carries the disclosure that the layout is this tool's own, and a
// download filename carries nothing identifying beyond the contractor's own code.
func TestAPIExportsDiscloseTheLayout(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	for _, target := range []string{
		"/api/site-report.csv?site=MLA-B&asOf=2026-12-15",
		"/api/units.csv",
		"/api/history.csv",
		"/api/interval-shape.csv",
	} {
		rec := call(t, s, "GET", target, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", target, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "THIS TOOL'S OWN WORKING LAYOUT") {
			t.Errorf("GET %s: no disclosure in the file", target)
		}
		disposition := rec.Header().Get("Content-Disposition")
		for _, leak := range []string{"Acme", "Reyes", "555", "Tower"} {
			if strings.Contains(disposition, leak) {
				t.Errorf("GET %s: the filename carries %q: %s", target, leak, disposition)
			}
		}
	}
	report := call(t, s, "GET", "/api/site-report.csv?site=MLA-B&asOf=2026-12-15", nil).Body.String()
	if !strings.Contains(report, "DRAFT — NOT FOR ISSUE") {
		t.Error("the site report is not stamped a draft")
	}
}

// The asset register goes out and comes back through the API, warnings and all.
func TestAPIImportUnits(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	csvBody := "asset_tag,site_code,type,capacity,capacity_unit,location\n" +
		"EXT-C,MLA-B,water,9,L,stair 3\n" +
		"EXT-D,NOWHERE,water,9,L,stair 4\n" +
		"EXT-E,MLA-B,plasma,9,L,stair 5\n"
	req := httptest.NewRequest("POST", "/api/units.csv", strings.NewReader(csvBody))
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	var out importResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Imported != 1 {
		t.Errorf("imported = %d, want only the good row", out.Imported)
	}
	if len(out.Warnings) != 2 {
		t.Errorf("warnings = %v, want one for the unknown site and one for the unknown class", out.Warnings)
	}
}

// The state payload carries the interval shape and the layout disclosure, so the
// interface shows both without having its own copy to drift.
func TestAPIStateCarriesTheShapeAndTheDisclosure(t *testing.T) {
	s, _ := testServer(t)
	out := mustCall(t, s, "GET", "/api/state", nil)

	if len(out["intervals"].([]any)) != 0 {
		t.Fatal("a fresh register came back with intervals in it")
	}
	shape := out["intervalShape"].([]any)
	if len(shape) < 10 {
		t.Fatalf("the interval shape has %d fields", len(shape))
	}
	layout := out["layout"].(map[string]any)
	if layout["name"] != fireext.LayoutName {
		t.Errorf("layout name = %v", layout["name"])
	}
	if !strings.Contains(layout["disclosure"].(string), "not a prescribed form") {
		t.Errorf("disclosure = %v", layout["disclosure"])
	}
}

// A request body with a field the tool does not know is refused rather than
// silently ignored: a typo in a date field name would otherwise mean a unit was
// saved with no commissioning date and nobody would see it.
func TestUnknownFieldsAreRefused(t *testing.T) {
	s, _ := testServer(t)
	mustCall(t, s, "PUT", "/api/site", map[string]any{"code": "S1", "name": "Tower", "regime": "IN"})
	rec := call(t, s, "PUT", "/api/unit", map[string]any{
		"tag": "EXT-1", "siteCode": "S1", "type": "co2", "commisioned": "2020-01-01",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a mis-spelled field was accepted: %d %s", rec.Code, rec.Body.String())
	}
}

// ---------- the store ----------

// A data file that will not parse stops the tool with an explanation. It is
// never treated as an empty register, which would read as a contractor with
// nothing to worry about.
func TestCorruptDataFileRefusesToStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenStore(path)
	if err == nil {
		t.Fatal("a corrupt register was loaded as an empty one")
	}
	if !strings.Contains(err.Error(), "will not parse") || !strings.Contains(err.Error(), "Nothing has been changed") {
		t.Errorf("err = %v", err)
	}
}

// A missing file is an empty register and leaves nothing behind until something
// is saved.
func TestMissingDataFileIsAnEmptyRegister(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the file was created by opening it")
	}
	store.Read(func(r *fireext.Register) {
		if len(r.Units) != 0 || len(r.Intervals) != 0 {
			t.Error("an empty register is not empty")
		}
	})
}

// Everything written survives a reload, including the correction links and the
// recording timestamps.
func TestRegisterSurvivesAReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	server := NewServer(store, os.DirFS(dir))
	seed(t, server)
	first := mustCall(t, server, "POST", "/api/service", map[string]any{
		"tag": "EXT-A", "kind": "hydro", "servicedOn": "2024-02-01",
	})
	mustCall(t, server, "POST", "/api/service", map[string]any{
		"tag": "EXT-A", "kind": "hydro", "servicedOn": "2024-03-01", "supersedes": first["id"],
	})

	reloaded, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	reloaded.Read(func(r *fireext.Register) {
		if len(r.Units) != 2 || len(r.Services) != 3 || len(r.Intervals) != 1 {
			t.Fatalf("after a reload: %d units, %d entries, %d intervals", len(r.Units), len(r.Services), len(r.Intervals))
		}
		original, ok := r.FindEntry(first["id"].(string))
		if !ok || !original.Superseded() {
			t.Error("the correction link did not survive the reload")
		}
		if original.RecordedAt.IsZero() {
			t.Error("the recording timestamp did not survive the reload")
		}
		if !r.Intervals[0].Confirmed {
			t.Error("the confirmation did not survive the reload")
		}
	})

	// The file is the owner's and nobody else's.
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("data file mode = %v", info.Mode().Perm())
	}
}
