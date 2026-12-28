package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/textile-zld-cetp-effluent-compliance-log/internal/effluent"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large: one day's reading is a few hundred bytes.
const maxBodyBytes = 1 << 20 // 1 MiB

// siblingTool is the companion that owns consent applications and the periodic
// returns. This tool deliberately does not reimplement them.
const siblingTool = "https://sreenivas-sadhu-prabhakara.github.io/spcb-consent-cte-cto-form/"

// Server wires the local web interface and the JSON API over one Store.
//
// There is no route that edits or deletes an entry, because there is no method
// in the domain that does either. The only way into the register is POST
// /api/entry, which appends.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	// now is the clock. Tests replace it; nothing else does.
	now func() time.Time
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(), now: time.Now}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/register", s.handleRegister)
	s.mux.HandleFunc("GET /api/overview", s.handleOverview)
	s.mux.HandleFunc("GET /api/register.csv", s.handleRegisterCSV)
	s.mux.HandleFunc("GET /api/verify", s.handleVerify)

	s.mux.HandleFunc("POST /api/entry", s.handleAppendEntry)

	s.mux.HandleFunc("PUT /api/unit", s.handlePutUnit)
	s.mux.HandleFunc("PUT /api/point", s.handlePutPoint)
	s.mux.HandleFunc("DELETE /api/point", s.handleDeletePoint)
	s.mux.HandleFunc("PUT /api/limit", s.handlePutLimit)
	s.mux.HandleFunc("POST /api/limit/confirm", s.handleConfirmLimit)
	s.mux.HandleFunc("DELETE /api/limit", s.handleDeleteLimit)
	s.mux.HandleFunc("PUT /api/consent", s.handlePutConsent)
	s.mux.HandleFunc("DELETE /api/consent", s.handleDeleteConsent)
}

// ---------- reads ----------

type stateResponse struct {
	Today            effluent.Date        `json:"today"`
	DataFile         string               `json:"dataFile"`
	CanonicalVersion string               `json:"canonicalVersion"`
	LayoutNotice     string               `json:"layoutNotice"`
	SiblingTool      string               `json:"siblingTool"`
	Rules            []ruleInfo           `json:"rules"`
	Parameters       []effluent.Parameter `json:"parameters"`
	Unit             effluent.UnitDetails `json:"unit"`
	Points           []effluent.Point     `json:"points"`
	Limits           []effluent.Limit     `json:"limits"`
	Consents         []consentInfo        `json:"consents"`
	Unconfirmed      []effluent.Limit     `json:"unconfirmedLimits"`
	Entries          int                  `json:"entries"`
	ExportColumns    []string             `json:"exportColumns"`
}

type ruleInfo struct {
	Name string `json:"name"`
	Note string `json:"note"`
}

type consentInfo struct {
	effluent.Consent
	KindLabel string `json:"kindLabel"`
	Lapsed    bool   `json:"lapsed"`
	// DatePassed: a Consent to Operate's printed date, on or after 27 January
	// 2026, has gone by; its limits still apply until amended or cancelled.
	DatePassed bool `json:"datePassed"`
	// PrintedUnderNewRule: a Consent to Operate printing an end date on or
	// after 27 January 2026, so the days left are not a countdown to a lapse.
	PrintedUnderNewRule bool `json:"printedUnderNewRule"`
	DaysLeft            int  `json:"daysLeft"`
	HasExpiry           bool `json:"hasExpiry"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	today := effluent.DateOf(s.now())
	out := stateResponse{
		Today:            today,
		DataFile:         s.store.Path(),
		CanonicalVersion: effluent.CanonicalV1,
		LayoutNotice:     effluent.LayoutNotice,
		SiblingTool:      siblingTool,
		Parameters:       effluent.Parameters(),
		ExportColumns:    effluent.ExportColumns,
		Rules: []ruleInfo{
			{Name: effluent.RuleWaterAct, Note: "The Act the consent is issued under. The tool names it; it implements none of its figures, because the figures are in the consent."},
			{Name: effluent.RuleConsent, Note: "Where every limit in this tool comes from. Each one is typed in by the operator with the reference of the document it was read off, and is unverified until confirmed. Since 27 January 2026 a Consent to Operate stays valid until cancelled (" + effluent.CTORuleSource + "); its limits apply until the Board amends or cancels it."},
			{Name: effluent.RuleZLD, Note: "Zero liquid discharge conditions are imposed unit by unit. Record them as limits against the relevant monitoring point, with the condition number."},
			{Name: effluent.RuleHazWaste, Note: "Recorded here only so a limit can cite the authorisation it came from and so a lapsed authorisation is visible. The returns themselves are a different tool."},
		},
		Points:      []effluent.Point{},
		Limits:      []effluent.Limit{},
		Consents:    []consentInfo{},
		Unconfirmed: []effluent.Limit{},
	}
	s.store.Read(func(register *effluent.Register) {
		out.Unit = register.Unit
		out.Points = append(out.Points, register.Points...)
		out.Limits = append(out.Limits, register.Limits...)
		out.Unconfirmed = append(out.Unconfirmed, register.UnconfirmedLimits()...)
		out.Entries = len(register.Entries)
		for _, c := range register.Consents {
			info := consentInfo{Consent: c, KindLabel: c.KindLabel(), Lapsed: c.LapsedOn(today), DatePassed: c.DatePassedOn(today), PrintedUnderNewRule: c.UnderUntilCancelledRule(), HasExpiry: !c.ValidTo.Zero()}
			if info.HasExpiry {
				info.DaysLeft = c.ValidTo.DaysSince(today)
			}
			out.Consents = append(out.Consents, info)
		}
	})
	writeJSON(w, http.StatusOK, out)
}

type registerResponse struct {
	Rows    []effluent.DayRow `json:"rows"`
	Summary effluent.Summary  `json:"summary"`
	// Unconfirmed repeats the blocking limits here so the register view can say
	// why a logged day carries no verdict without a second request.
	Unconfirmed []effluent.Limit `json:"unconfirmedLimits"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	point, from, to, err := spanParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := effluent.DateOf(s.now())
	out := registerResponse{Rows: []effluent.DayRow{}, Unconfirmed: []effluent.Limit{}}
	var domainErr error
	s.store.Read(func(register *effluent.Register) {
		rows, summary, err := register.Days(point, from, to, today)
		if err != nil {
			domainErr = err
			return
		}
		out.Rows = rows
		out.Summary = summary
		out.Unconfirmed = append(out.Unconfirmed, register.UnconfirmedLimits()...)
	})
	if domainErr != nil {
		writeError(w, http.StatusBadRequest, domainErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	from, to, err := datesParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := effluent.DateOf(s.now())
	out := []effluent.Summary{}
	var domainErr error
	s.store.Read(func(register *effluent.Register) {
		summaries, err := register.Overview(from, to, today)
		if err != nil {
			domainErr = err
			return
		}
		out = summaries
	})
	if domainErr != nil {
		writeError(w, http.StatusBadRequest, domainErr)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRegisterCSV(w http.ResponseWriter, r *http.Request) {
	point, from, to, err := spanParams(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	today := effluent.DateOf(s.now())
	var (
		rows        []effluent.DayRow
		summary     effluent.Summary
		unconfirmed []effluent.Limit
		opts        effluent.ExportOptions
		domainErr   error
	)
	s.store.Read(func(register *effluent.Register) {
		built, sum, err := register.Days(point, from, to, today)
		if err != nil {
			domainErr = err
			return
		}
		rows, summary = built, sum
		unconfirmed = register.UnconfirmedLimits()
		p, _ := register.Point(point)
		opts = effluent.ExportOptions{Unit: register.Unit, PointLabel: p.Label, Generated: s.now()}
	})
	if domainErr != nil {
		writeError(w, http.StatusBadRequest, domainErr)
		return
	}

	// The filename carries the point and the span, never an operator's name.
	name := fmt.Sprintf("effluent-register-%s-%s-to-%s.csv", safeName(point), from, to)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	if err := effluent.WriteRegisterCSV(w, rows, summary, unconfirmed, opts); err != nil {
		// The header is already out, so the only honest thing left is to make
		// the file obviously broken rather than silently short.
		fmt.Fprintf(w, "\nEXPORT FAILED PART WAY THROUGH: %v — do not use this file\n", err)
	}
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var out effluent.VerifyResult
	s.store.Read(func(register *effluent.Register) { out = register.Verify() })
	writeJSON(w, http.StatusOK, out)
}

// ---------- the one write into the register ----------

type readingRequest struct {
	Quantity string `json:"quantity"`
	// Value is the number as typed. An empty string means the parameter was not
	// measured that day and is skipped — it is never read as nought, because
	// nought flow is a real and very different claim from no reading taken.
	Value string `json:"value"`
}

type entryRequest struct {
	Point       string           `json:"point"`
	ReadingDate effluent.Date    `json:"readingDate"`
	SampleTime  string           `json:"sampleTime"`
	Readings    []readingRequest `json:"readings"`
	MeterNote   string           `json:"meterNote"`
	Operator    string           `json:"operator"`
	Remark      string           `json:"remark"`
	Supersedes  int              `json:"supersedes"`
	Reason      string           `json:"reason"`
	// RecordedAt is accepted and then thrown away. The recording time comes
	// from the clock inside the append path and from nowhere else: that is the
	// only reason the field is worth anything on a register where back-filling
	// a missed day is the temptation.
	RecordedAt json.RawMessage `json:"recordedAt"`
}

type appendResponse struct {
	Entry   effluent.Entry   `json:"entry"`
	Flags   []effluent.Flag  `json:"flags"`
	Verdict effluent.Verdict `json:"verdict"`
	// LoggedLate and LateDays are repeated at the top level because this is the
	// moment to tell the operator their entry is marked late.
	LoggedLate bool   `json:"loggedLate"`
	LateDays   int    `json:"lateDays"`
	Note       string `json:"note"`
}

func (s *Server) handleAppendEntry(w http.ResponseWriter, r *http.Request) {
	var in entryRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	draft := effluent.Entry{
		Point:       in.Point,
		ReadingDate: in.ReadingDate,
		SampleTime:  in.SampleTime,
		MeterNote:   in.MeterNote,
		Operator:    in.Operator,
		Remark:      in.Remark,
		Supersedes:  in.Supersedes,
		Reason:      in.Reason,
	}
	for _, reading := range in.Readings {
		if strings.TrimSpace(reading.Value) == "" {
			continue
		}
		quantity, err := effluent.ParseQuantity(reading.Quantity)
		if err != nil {
			writeError(w, http.StatusBadRequest, err)
			return
		}
		value, err := effluent.ParseDecimal(reading.Value)
		if err != nil {
			writeError(w, http.StatusBadRequest, fmt.Errorf("%s: %w", quantity.Label(), err))
			return
		}
		draft.Readings = append(draft.Readings, effluent.Reading{Quantity: quantity, Value: value})
	}

	var saved effluent.Entry
	if err := s.store.Write(func(register *effluent.Register) error {
		written, err := register.Append(draft, s.now())
		if err != nil {
			return err
		}
		saved = written
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	out := appendResponse{Entry: saved, Flags: []effluent.Flag{}, LoggedLate: saved.LoggedLate(), LateDays: saved.LateDays()}
	s.store.Read(func(register *effluent.Register) {
		for _, reading := range saved.Readings {
			out.Flags = append(out.Flags, effluent.CheckReading(register.Limits, register.Consents, saved.Point, reading, saved.ReadingDate)...)
		}
	})
	out.Verdict = effluent.WorstVerdict(out.Flags)
	switch {
	case out.LateDays > 0:
		out.Note = fmt.Sprintf("Recorded as entry %d and marked LOGGED LATE: written %d day(s) after the reading date it asserts. The mark appears on the register and on every export and cannot be removed.", saved.Seq, out.LateDays)
	default:
		out.Note = fmt.Sprintf("Recorded as entry %d on the day of the reading.", saved.Seq)
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- configuration ----------

func (s *Server) handlePutUnit(w http.ResponseWriter, r *http.Request) {
	var in effluent.UnitDetails
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *effluent.Register) error {
		register.Unit = in
		return nil
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutPoint(w http.ResponseWriter, r *http.Request) {
	var in effluent.Point
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *effluent.Register) error {
		return register.PutPoint(in)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeletePoint(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *effluent.Register) error {
		return register.RemovePoint(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type limitRequest struct {
	ID            string        `json:"id"`
	Point         string        `json:"point"`
	Quantity      string        `json:"quantity"`
	Bound         string        `json:"bound"`
	Value         string        `json:"value"`
	ConsentRef    string        `json:"consentRef"`
	Clause        string        `json:"clause"`
	EffectiveFrom effluent.Date `json:"effectiveFrom"`
	Note          string        `json:"note"`
}

func (s *Server) handlePutLimit(w http.ResponseWriter, r *http.Request) {
	var in limitRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	quantity, err := effluent.ParseQuantity(in.Quantity)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	bound, err := effluent.ParseBound(in.Bound)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	value, err := effluent.ParseDecimal(in.Value)
	if err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("the limit figure: %w", err))
		return
	}
	limit := effluent.Limit{
		ID: strings.TrimSpace(in.ID), Point: in.Point, Quantity: quantity, Bound: bound,
		Value: value, ConsentRef: in.ConsentRef, Clause: in.Clause,
		EffectiveFrom: in.EffectiveFrom, Note: in.Note,
	}
	if err := s.store.Write(func(register *effluent.Register) error {
		_, err := register.PutLimit(limit)
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

type confirmRequest struct {
	ID string `json:"id"`
	By string `json:"by"`
}

func (s *Server) handleConfirmLimit(w http.ResponseWriter, r *http.Request) {
	var in confirmRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *effluent.Register) error {
		_, err := register.ConfirmLimit(strings.TrimSpace(in.ID), in.By, s.now())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeleteLimit(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if err := s.store.Write(func(register *effluent.Register) error {
		return register.RemoveLimit(id)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handlePutConsent(w http.ResponseWriter, r *http.Request) {
	var in effluent.Consent
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(register *effluent.Register) error {
		return register.PutConsent(in)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

func (s *Server) handleDeleteConsent(w http.ResponseWriter, r *http.Request) {
	reference := strings.TrimSpace(r.URL.Query().Get("reference"))
	if err := s.store.Write(func(register *effluent.Register) error {
		return register.RemoveConsent(reference)
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// spanParams reads the monitoring point and the span of days being asked about.
func spanParams(r *http.Request) (point string, from, to effluent.Date, err error) {
	point = strings.TrimSpace(r.URL.Query().Get("point"))
	if point == "" {
		return "", effluent.Date{}, effluent.Date{}, fmt.Errorf("say which monitoring point to show")
	}
	from, to, err = datesParam(r)
	return point, from, to, err
}

// datesParam reads from and to, defaulting to the calendar month a given month
// parameter names, so the interface can ask for "2026-12" and get its days.
func datesParam(r *http.Request) (from, to effluent.Date, err error) {
	query := r.URL.Query()
	if month := strings.TrimSpace(query.Get("month")); month != "" {
		parts := strings.Split(month, "-")
		if len(parts) != 2 {
			return from, to, fmt.Errorf("%q is not a month in YYYY-MM form", month)
		}
		year, errY := strconv.Atoi(parts[0])
		monthNo, errM := strconv.Atoi(parts[1])
		if errY != nil || errM != nil || monthNo < 1 || monthNo > 12 || year < 1900 || year > 2200 {
			return from, to, fmt.Errorf("%q is not a month in YYYY-MM form", month)
		}
		days := effluent.MonthDays(year, time.Month(monthNo))
		return days[0], days[len(days)-1], nil
	}
	from, err = effluent.ParseDate(query.Get("from"))
	if err != nil {
		return from, to, err
	}
	to, err = effluent.ParseDate(query.Get("to"))
	if err != nil {
		return from, to, err
	}
	if from.Zero() || to.Zero() {
		return from, to, fmt.Errorf("say which days to show, as a month or as a from and a to date")
	}
	return from, to, nil
}

// safeName keeps a monitoring point identifier usable in a filename.
func safeName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + 32)
		default:
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "point"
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
