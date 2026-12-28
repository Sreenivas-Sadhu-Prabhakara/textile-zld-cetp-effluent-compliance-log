package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/textile-zld-cetp-effluent-compliance-log/internal/effluent"
)

// newTestServer builds a server over a data file in a temporary directory, with
// the clock fixed at 18:00 on 10 December 2026.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	store, err := OpenStore(filepath.Join(t.TempDir(), "register.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	s := NewServer(store, os.DirFS(t.TempDir()))
	s.now = func() time.Time { return time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC) }
	return s
}

func do(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func mustDo(t *testing.T, s *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := do(t, s, method, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
	}
	return rec
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

const pointBody = `{"id":"etp-outlet","label":"ETP final outlet to CETP","loggingFrom":"2026-12-01","loggingTo":"","note":"","required":["ph","flow","tds"]}`

func TestStateCarriesWhatTheInterfaceNeedsToBeHonest(t *testing.T) {
	s := newTestServer(t)
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))

	if state.Today.String() != "2026-12-10" {
		t.Errorf("today = %s", state.Today)
	}
	if state.CanonicalVersion != effluent.CanonicalV1 {
		t.Errorf("canonical version = %q", state.CanonicalVersion)
	}
	if !strings.Contains(state.LayoutNotice, "this tool's own working layout") {
		t.Errorf("layout notice = %q", state.LayoutNotice)
	}
	if !strings.Contains(state.SiblingTool, "spcb-consent-cte-cto-form") {
		t.Errorf("sibling tool = %q", state.SiblingTool)
	}
	if len(state.Points) != 0 || len(state.Limits) != 0 || state.Entries != 0 {
		t.Error("a fresh register is not empty")
	}
	if len(state.Rules) == 0 || !strings.Contains(state.Rules[0].Name, "Water (Prevention and Control of Pollution) Act, 1974") {
		t.Errorf("rules = %+v", state.Rules)
	}
	if len(state.ExportColumns) != len(effluent.ExportColumns) {
		t.Error("the export columns are not published to the interface")
	}
}

func TestTheServerIgnoresACallerSuppliedRecordingTime(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)

	// The reading claims 1 December and the caller claims it was written on 1
	// December. The clock says 10 December, and the clock wins.
	body := `{"point":"etp-outlet","readingDate":"2026-12-01","sampleTime":"09:30",
	  "readings":[{"quantity":"ph","value":"7.20"}],
	  "operator":"S. Kumar","recordedAt":"2026-12-01T09:30:00Z"}`
	out := decode[appendResponse](t, mustDo(t, s, "POST", "/api/entry", body))

	if !out.Entry.RecordedAt.Equal(time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC)) {
		t.Fatalf("recorded at %s — the caller's time was used", out.Entry.RecordedAt)
	}
	if !out.LoggedLate || out.LateDays != 9 {
		t.Fatalf("logged late = %v / %d days, want true / 9", out.LoggedLate, out.LateDays)
	}
	if !strings.Contains(out.Note, "LOGGED LATE") {
		t.Errorf("the response does not tell the operator the entry is marked late: %q", out.Note)
	}
}

func TestThereIsNoWayToEditOrDeleteAnEntry(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-01","readings":[{"quantity":"ph","value":"7.20"}],"operator":"S. Kumar"}`)

	for _, method := range []string{"PUT", "PATCH", "DELETE"} {
		rec := do(t, s, method, "/api/entry?seq=1", `{"point":"etp-outlet"}`)
		if rec.Code == http.StatusOK {
			t.Fatalf("%s /api/entry was accepted — the register is not append-only", method)
		}
	}
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if state.Entries != 1 {
		t.Fatalf("entries = %d", state.Entries)
	}
}

func TestABlankReadingIsNotStoredAsNought(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	body := `{"point":"etp-outlet","readingDate":"2026-12-10",
	  "readings":[{"quantity":"ph","value":"7.20"},{"quantity":"flow","value":""},{"quantity":"tds","value":"  "}],
	  "operator":"S. Kumar"}`
	out := decode[appendResponse](t, mustDo(t, s, "POST", "/api/entry", body))
	if len(out.Entry.Readings) != 1 {
		t.Fatalf("readings = %+v — a blank field became a reading", out.Entry.Readings)
	}
	if out.Entry.Readings[0].Quantity != effluent.PH {
		t.Fatalf("stored %q", out.Entry.Readings[0].Quantity)
	}
}

func TestTheServerRefusesWhatCannotBeAReading(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	for _, body := range []string{
		`{"point":"etp-outlet","readingDate":"2026-12-10","readings":[{"quantity":"COD","value":"250"}],"operator":"S. Kumar"}`,
		`{"point":"etp-outlet","readingDate":"2026-12-10","readings":[{"quantity":"— choose —","value":"7"}],"operator":"S. Kumar"}`,
		`{"point":"etp-outlet","readingDate":"2026-12-10","readings":[{"quantity":"ph","value":"15"}],"operator":"S. Kumar"}`,
		`{"point":"etp-outlet","readingDate":"2026-12-10","readings":[{"quantity":"flow","value":"-1"}],"operator":"S. Kumar"}`,
		`{"point":"etp-outlet","readingDate":"2026-12-10","readings":[{"quantity":"ph","value":"seven"}],"operator":"S. Kumar"}`,
		`{"point":"etp-outlet","readingDate":"2026-12-11","readings":[{"quantity":"ph","value":"7"}],"operator":"S. Kumar"}`,
		`{"point":"nowhere","readingDate":"2026-12-10","readings":[{"quantity":"ph","value":"7"}],"operator":"S. Kumar"}`,
	} {
		rec := do(t, s, "POST", "/api/entry", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s was answered %d", body, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "error") {
			t.Errorf("the refusal carries no message: %s", rec.Body.String())
		}
	}
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	if state.Entries != 0 {
		t.Fatalf("%d refused entries reached the register", state.Entries)
	}
}

func TestTheRegisterViewShowsGapsAndCountsThem(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	for _, day := range []string{"2026-12-01", "2026-12-02", "2026-12-05"} {
		mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"`+day+`","readings":[{"quantity":"ph","value":"7.20"},{"quantity":"flow","value":"410.000"},{"quantity":"tds","value":"2100"}],"operator":"S. Kumar"}`)
	}

	out := decode[registerResponse](t, mustDo(t, s, "GET", "/api/register?point=etp-outlet&month=2026-12", ""))
	if len(out.Rows) != 31 {
		t.Fatalf("rows = %d, want 31", len(out.Rows))
	}
	// 3, 4, 6, 7, 8, 9, 10 December have no reading; 11 onwards is still to come.
	if out.Summary.Missing != 7 {
		t.Fatalf("missing = %d, want 7", out.Summary.Missing)
	}
	if out.Summary.Logged != 3 || out.Summary.NotRequired != 21 {
		t.Fatalf("summary = %+v", out.Summary)
	}
	if len(out.Summary.MissingDates) != 7 {
		t.Fatalf("missing dates = %v", out.Summary.MissingDates)
	}
}

func TestAnUnconfirmedLimitBlocksTheVerdictThroughTheAPI(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "PUT", "/api/limit", `{"id":"","point":"etp-outlet","quantity":"ph","bound":"max","value":"9.00","consentRef":"TNPCB/CTO/2026/0001","clause":"condition 3(a)","effectiveFrom":"","note":""}`)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-01","readings":[{"quantity":"ph","value":"9.40"}],"operator":"S. Kumar"}`)

	out := decode[registerResponse](t, mustDo(t, s, "GET", "/api/register?point=etp-outlet&from=2026-12-01&to=2026-12-01", ""))
	row := out.Rows[0]
	if row.Verdict != effluent.VerdictUnconfirmed {
		t.Fatalf("verdict = %q, want no verdict while the limit is unconfirmed", row.Verdict)
	}
	if len(out.Unconfirmed) != 1 {
		t.Fatalf("the register view does not say which limit is blocking: %+v", out.Unconfirmed)
	}

	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	id := state.Limits[0].ID
	mustDo(t, s, "POST", "/api/limit/confirm", `{"id":"`+id+`","by":"M. Raja, works manager"}`)

	out = decode[registerResponse](t, mustDo(t, s, "GET", "/api/register?point=etp-outlet&from=2026-12-01&to=2026-12-01", ""))
	row = out.Rows[0]
	if row.Verdict != effluent.VerdictExcursion {
		t.Fatalf("verdict = %q, want an excursion once the limit is confirmed", row.Verdict)
	}
	if !strings.Contains(row.Flags[0].Rule, "TNPCB/CTO/2026/0001") {
		t.Errorf("the finding does not cite the consent: %s", row.Flags[0].Rule)
	}
}

func TestTheCSVExportIsServedWithItsNoticeAndItsGaps(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-01","readings":[{"quantity":"ph","value":"7.20"}],"operator":"S. Kumar"}`)

	rec := mustDo(t, s, "GET", "/api/register.csv?point=etp-outlet&from=2026-12-01&to=2026-12-03", "")
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("content type = %q", got)
	}
	disposition := rec.Header().Get("Content-Disposition")
	if !strings.Contains(disposition, "effluent-register-etp-outlet-2026-12-01-to-2026-12-03.csv") {
		t.Errorf("content disposition = %q", disposition)
	}
	// The filename names the point and the span and nobody's name.
	if strings.Contains(disposition, "Kumar") {
		t.Error("an operator's name reached the filename")
	}
	body := rec.Body.String()
	for _, want := range []string{"LAYOUT NOTICE", "DRAFT — NOT FOR FILING", "NO READING RECORDED FOR THIS DAY", "2026-12-02"} {
		if !strings.Contains(body, want) {
			t.Errorf("the export does not contain %q", want)
		}
	}
}

func TestVerifyIsServedAndSpotsAChangedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, os.DirFS(t.TempDir()))
	s.now = func() time.Time { return time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC) }

	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-01","readings":[{"quantity":"ph","value":"9.80"}],"operator":"S. Kumar"}`)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-02","readings":[{"quantity":"ph","value":"7.10"}],"operator":"S. Kumar"}`)

	result := decode[effluent.VerifyResult](t, mustDo(t, s, "GET", "/api/verify", ""))
	if !result.OK || result.Checked != 2 {
		t.Fatalf("a register nobody touched did not verify: %+v", result)
	}

	// Edit the saved file and reopen it, which is what a quiet edit looks like.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(raw), `"9.80"`, `"7.80"`, 1)
	if edited == string(raw) {
		t.Fatal("the test did not find the value it meant to change")
	}
	if err := os.WriteFile(path, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(reopened, os.DirFS(t.TempDir()))
	result = decode[effluent.VerifyResult](t, mustDo(t, s2, "GET", "/api/verify", ""))
	if result.OK {
		t.Fatal("a changed data file verified as sound")
	}
	if result.BreakSeq != 1 {
		t.Fatalf("verify blamed entry %d, want entry 1", result.BreakSeq)
	}
}

func TestADataFileThatWillNotParseIsAnErrorNotAnEmptyRegister(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("a corrupt register loaded as an empty one, which would show nought gaps and nought readings")
	}
}

func TestTheStoreSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "register.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(store, os.DirFS(t.TempDir()))
	s.now = func() time.Time { return time.Date(2026, 12, 10, 18, 0, 0, 0, time.UTC) }
	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "POST", "/api/entry", `{"point":"etp-outlet","readingDate":"2026-12-01","readings":[{"quantity":"flow","value":"412.500"}],"operator":"S. Kumar"}`)

	reopened, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewServer(reopened, os.DirFS(t.TempDir()))
	state := decode[stateResponse](t, mustDo(t, s2, "GET", "/api/state", ""))
	if state.Entries != 1 || len(state.Points) != 1 {
		t.Fatalf("the register did not come back: %+v", state)
	}
	out := decode[registerResponse](t, mustDo(t, s2, "GET", "/api/register?point=etp-outlet&from=2026-12-01&to=2026-12-01", ""))
	if got := out.Rows[0].Entry.Readings[0].Value.String(); got != "412.500" {
		t.Fatalf("the flow came back as %q, want 412.500 to the figure it was typed at", got)
	}
}

func TestTheSpanHasToBeAskedForProperly(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/point", pointBody)
	for _, target := range []string{
		"/api/register?month=2026-12",
		"/api/register?point=etp-outlet",
		"/api/register?point=etp-outlet&month=2026-13",
		"/api/register?point=etp-outlet&month=december",
		"/api/register?point=etp-outlet&from=2026-12-01",
		"/api/register?point=etp-outlet&from=not-a-date&to=2026-12-02",
		"/api/register?point=nowhere&month=2026-12",
	} {
		if rec := do(t, s, "GET", target, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s was answered %d", target, rec.Code)
		}
	}
}

func TestConfigurationRoutesValidate(t *testing.T) {
	s := newTestServer(t)
	if rec := do(t, s, "PUT", "/api/point", `{"id":"","label":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a nameless point was accepted: %d", rec.Code)
	}
	if rec := do(t, s, "PUT", "/api/consent", `{"reference":"X","kind":"licence","authority":"","validFrom":"","validTo":"","note":""}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a consent of an unknown kind was accepted: %d", rec.Code)
	}
	if rec := do(t, s, "DELETE", "/api/limit?id=nope", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("deleting a limit that does not exist was accepted: %d", rec.Code)
	}
	if rec := do(t, s, "POST", "/api/limit/confirm", `{"id":"nope","by":"M. Raja"}`); rec.Code != http.StatusBadRequest {
		t.Errorf("confirming a limit that does not exist was accepted: %d", rec.Code)
	}
	mustDo(t, s, "PUT", "/api/point", pointBody)
	mustDo(t, s, "PUT", "/api/limit", `{"id":"","point":"etp-outlet","quantity":"tds","bound":"max","value":"2100","consentRef":"TNPCB/CTO/2026/0001","clause":"","effectiveFrom":"","note":""}`)
	if rec := do(t, s, "POST", "/api/limit/confirm", `{"id":"etp-outlet-tds-max","by":"  "}`); rec.Code != http.StatusBadRequest {
		t.Errorf("a confirmation with nobody's name on it was accepted: %d", rec.Code)
	}
}

// A CTO printing a date still to come under the 2026 rule is flagged, so the
// interface does not count it down as an expiry; a hazardous waste
// authorisation and a date that ran out before 27 January 2026 are not.
func TestAPrintedDateUnderTheNewRuleIsNotACountdownToALapse(t *testing.T) {
	s := newTestServer(t)
	mustDo(t, s, "PUT", "/api/consent", `{"reference":"CTO/NEW","kind":"cto","validFrom":"2022-02-01","validTo":"2027-01-31"}`)
	mustDo(t, s, "PUT", "/api/consent", `{"reference":"CTO/OLD","kind":"cto","validFrom":"2020-12-01","validTo":"2026-01-26"}`)
	mustDo(t, s, "PUT", "/api/consent", `{"reference":"HW/1","kind":"hazwaste","validFrom":"2022-02-01","validTo":"2027-01-31"}`)
	state := decode[stateResponse](t, mustDo(t, s, "GET", "/api/state", ""))
	want := map[string]bool{"CTO/NEW": true, "CTO/OLD": false, "HW/1": false}
	for _, c := range state.Consents {
		if c.PrintedUnderNewRule != want[c.Reference] {
			t.Errorf("%s: printedUnderNewRule = %v", c.Reference, c.PrintedUnderNewRule)
		}
		if c.Reference == "CTO/NEW" && (c.Lapsed || c.DatePassed || c.DaysLeft != 52) {
			t.Errorf("CTO/NEW: lapsed %v, date passed %v, days left %d", c.Lapsed, c.DatePassed, c.DaysLeft)
		}
	}
}
