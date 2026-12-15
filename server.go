package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/fire-extinguisher-refill-compliance/internal/fireext"
	"github.com/sreenivas-sadhu-prabhakara/fire-extinguisher-refill-compliance/internal/qr"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large, and an asset register of a few thousand cylinders is well inside this.
const maxBodyBytes = 4 << 20 // 4 MiB

// Server wires the local web interface and the JSON API over one Store.
//
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and no
// outbound request of any kind.
//
// Note what is NOT routed here, and never will be: there is no PUT and no DELETE
// on /api/service. The service history is append-only in the domain and
// append-only at the edge, so a change of mind in the interface cannot become a
// change to the evidence.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another tab
	// from reading somebody's client list.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/board", s.handleBoard)
	s.mux.HandleFunc("GET /api/site", s.handleSite)
	s.mux.HandleFunc("GET /api/sites", s.handleSites)
	s.mux.HandleFunc("GET /api/unit", s.handleUnit)
	s.mux.HandleFunc("GET /api/lookup", s.handleLookup)
	s.mux.HandleFunc("GET /api/qr", s.handleQR)
	s.mux.HandleFunc("GET /api/reminders", s.handleReminders)

	s.mux.HandleFunc("GET /api/site-report.csv", s.handleSiteReportCSV)
	s.mux.HandleFunc("GET /api/units.csv", s.handleUnitsCSV)
	s.mux.HandleFunc("GET /api/history.csv", s.handleHistoryCSV)
	s.mux.HandleFunc("GET /api/interval-shape.csv", s.handleIntervalShapeCSV)

	s.mux.HandleFunc("PUT /api/site", s.handlePutSite)
	s.mux.HandleFunc("DELETE /api/site", s.handleDeleteSite)
	s.mux.HandleFunc("PUT /api/unit", s.handlePutUnit)
	s.mux.HandleFunc("DELETE /api/unit", s.handleDeleteUnit)
	s.mux.HandleFunc("PUT /api/interval", s.handlePutInterval)
	s.mux.HandleFunc("POST /api/interval/confirm", s.handleConfirmInterval)
	s.mux.HandleFunc("DELETE /api/interval", s.handleDeleteInterval)
	s.mux.HandleFunc("POST /api/service", s.handleAppendService)
	s.mux.HandleFunc("POST /api/reminder", s.handlePrepareReminder)
	s.mux.HandleFunc("POST /api/reminder/sent", s.handleConfirmSent)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	s.mux.HandleFunc("POST /api/units.csv", s.handleImportUnits)
}

// ---------- reads ----------

type stateResponse struct {
	Today     fireext.Date       `json:"today"`
	DataFile  string             `json:"dataFile"`
	Settings  fireext.Settings   `json:"settings"`
	Sites     []fireext.Site     `json:"sites"`
	Units     []fireext.Unit     `json:"units"`
	Intervals []fireext.Interval `json:"intervals"`
	Reminders []fireext.Reminder `json:"reminders"`
	Totals    fireext.Counts     `json:"totals"`

	Regimes       []regimeInfo         `json:"regimes"`
	Types         []fireext.TypeInfo   `json:"types"`
	Kinds         []fireext.KindInfo   `json:"kinds"`
	IntervalShape []fireext.ShapeField `json:"intervalShape"`
	Unverified    []fireext.Interval   `json:"unverifiedIntervals"`
	Layout        layoutInfo           `json:"layout"`
	Defaults      map[string]int       `json:"defaults"`
	Columns       map[string][]string  `json:"columns"`
}

type regimeInfo struct {
	Code    fireext.Regime `json:"code"`
	Label   string         `json:"label"`
	Country string         `json:"country"`
}

type layoutInfo struct {
	Name       string `json:"name"`
	Disclosure string `json:"disclosure"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := stateResponse{
		Today:         fireext.Today(),
		DataFile:      s.store.Path(),
		Types:         fireext.AllTypes(),
		Kinds:         fireext.AllKinds(),
		IntervalShape: fireext.IntervalShape(),
		Layout:        layoutInfo{Name: fireext.LayoutName, Disclosure: fireext.LayoutDisclosure},
		Defaults: map[string]int{
			"leadDays":          fireext.DefaultLeadDays,
			"maxLeadDays":       fireext.MaxLeadDays,
			"maxIntervalMonths": fireext.MaxIntervalMonths,
		},
		Columns: map[string][]string{
			"siteReport":     fireext.LayoutColumns(fireext.ReportSiteCompliance),
			"unitRegister":   fireext.LayoutColumns(fireext.ReportUnitRegister),
			"serviceHistory": fireext.LayoutColumns(fireext.ReportServiceHistory),
		},
	}
	for _, regime := range fireext.AllRegimes() {
		out.Regimes = append(out.Regimes, regimeInfo{Code: regime, Label: regime.Label(), Country: regime.Country()})
	}
	s.store.Read(func(register *fireext.Register) {
		out.Settings = register.Settings
		out.Sites = append([]fireext.Site{}, register.Sites...)
		out.Units = append([]fireext.Unit{}, register.Units...)
		out.Intervals = append([]fireext.Interval{}, register.Intervals...)
		out.Reminders = register.RemindersFor("")
		out.Unverified = register.UnverifiedIntervals()
		out.Totals = register.Totals(asOf)
	})
	writeJSON(w, http.StatusOK, out)
}

type boardResponse struct {
	AsOf   fireext.Date      `json:"asOf"`
	Rows   []fireext.UnitRow `json:"rows"`
	Counts fireext.Counts    `json:"counts"`
}

func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := boardResponse{AsOf: asOf, Rows: []fireext.UnitRow{}}
	s.store.Read(func(register *fireext.Register) {
		out.Rows = append(out.Rows, register.Board(asOf)...)
	})
	out.Counts = fireext.Summarise(out.Rows)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSite(w http.ResponseWriter, r *http.Request) {
	rollup, err := s.rollup(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, rollup)
}

func (s *Server) rollup(r *http.Request) (fireext.SiteRollup, error) {
	asOf, err := asOfParam(r)
	if err != nil {
		return fireext.SiteRollup{}, err
	}
	code := strings.TrimSpace(r.URL.Query().Get("site"))
	if code == "" {
		return fireext.SiteRollup{}, fmt.Errorf("which site? pass ?site=<code>")
	}
	var out fireext.SiteRollup
	var rollupErr error
	s.store.Read(func(register *fireext.Register) {
		out, rollupErr = register.Rollup(code, asOf)
	})
	return out, rollupErr
}

func (s *Server) handleSites(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := []fireext.SiteRollup{}
	s.store.Read(func(register *fireext.Register) {
		out = append(out, register.Rollups(asOf)...)
	})
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "sites": out})
}

type unitResponse struct {
	AsOf    fireext.Date           `json:"asOf"`
	Row     fireext.UnitRow        `json:"row"`
	History []fireext.ServiceEntry `json:"history"`
	// QRPayload is what the printed tag carries, shown beside the image so the
	// operator can see it is a tag and not a web address.
	QRPayload string `json:"qrPayload"`
}

func (s *Server) handleUnit(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	out := unitResponse{AsOf: asOf, History: []fireext.ServiceEntry{}}
	found := false
	s.store.Read(func(register *fireext.Register) {
		unit, ok := register.FindUnit(tag)
		if !ok {
			return
		}
		found = true
		out.Row = register.Row(unit, asOf)
		out.History = append(out.History, register.EntriesFor(unit.Tag)...)
		out.QRPayload = unit.QRPayload()
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("no extinguisher with tag %q is on the register", tag))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleLookup resolves a scanned tag payload. A payload that is not one of this
// register's tags, and a tag that is not on the register, are two different
// answers and neither of them is silence.
func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	payload := strings.TrimSpace(r.URL.Query().Get("payload"))
	tag, err := fireext.TagFromPayload(payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	found := false
	s.store.Read(func(register *fireext.Register) {
		_, found = register.FindUnit(tag)
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("tag %s was read from the code, but no extinguisher with that tag is on this register", tag))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"tag": tag})
}

// handleQR draws one unit's printed tag.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	var payload string
	s.store.Read(func(register *fireext.Register) {
		if unit, ok := register.FindUnit(tag); ok {
			payload = unit.QRPayload()
		}
	})
	if payload == "" {
		writeError(w, http.StatusNotFound, fmt.Errorf("no extinguisher with tag %q is on the register", tag))
		return
	}
	code, err := qr.Encode(payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if strings.ToLower(r.URL.Query().Get("format")) == "png" {
		scale := 8
		if raw := r.URL.Query().Get("scale"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 40 {
				writeError(w, http.StatusBadRequest, fmt.Errorf("%q is not a scale between 1 and 40", raw))
				return
			}
			scale = parsed
		}
		raw, err := code.PNG(scale)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	_, _ = io.WriteString(w, code.SVG())
}

func (s *Server) handleReminders(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("site"))
	out := []fireext.Reminder{}
	s.store.Read(func(register *fireext.Register) {
		out = append(out, register.RemindersFor(code)...)
	})
	writeJSON(w, http.StatusOK, map[string]any{"reminders": out})
}

// ---------- exports ----------

func (s *Server) handleSiteReportCSV(w http.ResponseWriter, r *http.Request) {
	rollup, err := s.rollup(r)
	if err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	// The filename carries the site code, which is the contractor's own label
	// for a building. No client name, address or contact number goes into a
	// filename, because a filename ends up in a mail client and a download
	// folder where nobody meant it to be read.
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", "site-compliance-report-"+safeFilePart(rollup.Site.Code)+".csv"))
	_ = fireext.WriteSiteReportCSV(w, rollup, true)
}

func (s *Server) handleUnitsCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="extinguisher-register.csv"`)
	s.store.Read(func(register *fireext.Register) {
		_ = fireext.WriteUnitRegisterCSV(w, register.Units)
	})
}

func (s *Server) handleHistoryCSV(w http.ResponseWriter, r *http.Request) {
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	name := "service-history.csv"
	if tag != "" {
		name = "service-history-" + safeFilePart(tag) + ".csv"
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	s.store.Read(func(register *fireext.Register) {
		if tag == "" {
			_ = fireext.WriteServiceHistoryCSV(w, register.AllEntries())
			return
		}
		_ = fireext.WriteServiceHistoryCSV(w, register.EntriesFor(tag))
	})
}

func (s *Server) handleIntervalShapeCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="interval-table-shape.csv"`)
	_ = fireext.WriteIntervalShapeCSV(w)
}

// ---------- writes ----------

func (s *Server) handlePutSite(w http.ResponseWriter, r *http.Request) {
	var in fireext.Site
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.Site
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.PutSite(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.URL.Query().Get("site"))
	if err := s.store.Write(func(register *fireext.Register) error {
		return register.RemoveSite(code)
	}); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": code})
}

func (s *Server) handlePutUnit(w http.ResponseWriter, r *http.Request) {
	var in fireext.Unit
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.Unit
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.PutUnit(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteUnit(w http.ResponseWriter, r *http.Request) {
	tag := strings.TrimSpace(r.URL.Query().Get("tag"))
	if err := s.store.Write(func(register *fireext.Register) error {
		return register.RemoveUnit(tag)
	}); err != nil {
		// A unit with history is a conflict, not a missing row: the thing exists
		// and the tool is refusing to destroy its evidence.
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": tag})
}

func (s *Server) handlePutInterval(w http.ResponseWriter, r *http.Request) {
	var in fireext.Interval
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.Interval
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.PutInterval(in)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type confirmRequest struct {
	ID string `json:"id"`
	By string `json:"by"`
}

func (s *Server) handleConfirmInterval(w http.ResponseWriter, r *http.Request) {
	var in confirmRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.Interval
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.ConfirmInterval(in.ID, in.By)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteInterval(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *fireext.Register) error {
		return register.RemoveInterval(id)
	}); err != nil {
		writeError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"removed": id})
}

// serviceRequest is deliberately narrower than fireext.ServiceEntry. The id, the
// sequence, the recording timestamp and the superseded link cannot be sent at
// all: they are the tool's, not the caller's.
type serviceRequest struct {
	Tag        string              `json:"tag"`
	Kind       fireext.ServiceKind `json:"kind"`
	ServicedOn fireext.Date        `json:"servicedOn"`
	Technician string              `json:"technician"`
	Reference  string              `json:"reference"`
	Notes      string              `json:"notes"`
	Supersedes string              `json:"supersedes"`
}

func (s *Server) handleAppendService(w http.ResponseWriter, r *http.Request) {
	var in serviceRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.ServiceEntry
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.Append(fireext.ServiceEntry{
			Tag: in.Tag, Kind: in.Kind, ServicedOn: in.ServicedOn,
			Technician: in.Technician, Reference: in.Reference,
			Notes: in.Notes, Supersedes: in.Supersedes,
		})
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type prepareRequest struct {
	Site string       `json:"site"`
	AsOf fireext.Date `json:"asOf"`
	By   string       `json:"by"`
}

func (s *Server) handlePrepareReminder(w http.ResponseWriter, r *http.Request) {
	var in prepareRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	asOf := in.AsOf
	if asOf.Zero() {
		asOf = fireext.Today()
	}
	var saved fireext.Reminder
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.PrepareReminder(in.Site, asOf, in.By)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type sentRequest struct {
	ID   string `json:"id"`
	By   string `json:"by"`
	Via  string `json:"via"`
	Note string `json:"note"`
}

func (s *Server) handleConfirmSent(w http.ResponseWriter, r *http.Request) {
	var in sentRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved fireext.Reminder
	if err := s.store.Write(func(register *fireext.Register) error {
		var err error
		saved, err = register.ConfirmSent(in.ID, in.By, in.Via, in.Note)
		return err
	}); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in fireext.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if in.LeadDays < 0 || in.LeadDays > fireext.MaxLeadDays {
		writeError(w, http.StatusBadRequest, fmt.Errorf("a reminder lead of %d days is outside 0 to %d", in.LeadDays, fireext.MaxLeadDays))
		return
	}
	if err := s.store.Write(func(register *fireext.Register) error {
		register.Settings = in
		register.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type importResponse struct {
	Mode     string         `json:"mode"`
	Imported int            `json:"imported"`
	Warnings []string       `json:"warnings"`
	Totals   fireext.Counts `json:"totals"`
}

// handleImportUnits brings an asset register in from a spreadsheet. It only ever
// merges: there is no replace mode, because replacing the asset register would
// orphan service history that cannot be deleted, and a half-orphaned evidence
// trail is worse than a duplicated row.
func (s *Server) handleImportUnits(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is too large to import: %w", err))
		return
	}
	imported, warnings, err := fireext.ReadUnitRegisterCSV(strings.NewReader(string(body)))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	out := importResponse{Mode: "merge", Warnings: warnings}
	if out.Warnings == nil {
		out.Warnings = []string{}
	}
	if err := s.store.Write(func(register *fireext.Register) error {
		for _, unit := range imported {
			if _, err := register.PutUnit(unit); err != nil {
				out.Warnings = append(out.Warnings, err.Error())
				continue
			}
			out.Imported++
		}
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	asOf := fireext.Today()
	s.store.Read(func(register *fireext.Register) { out.Totals = register.Totals(asOf) })
	writeJSON(w, http.StatusOK, out)
}

// ---------- plumbing ----------

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but it can be set to look ahead — "what is due by the end
// of March?" — or back.
func asOfParam(r *http.Request) (fireext.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		return fireext.Today(), nil
	}
	parsed, err := fireext.ParseDate(raw)
	if err != nil {
		return fireext.Date{}, err
	}
	if parsed.Zero() {
		return fireext.Today(), nil
	}
	return parsed, nil
}

// safeFilePart keeps a download filename to characters that survive every
// operating system, and carries nothing identifying beyond the contractor's own
// code for the thing.
func safeFilePart(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "site"
	}
	return out
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
