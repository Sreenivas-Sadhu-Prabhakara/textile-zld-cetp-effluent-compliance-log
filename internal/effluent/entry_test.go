package effluent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestChainVerifiesWhenNothingHasBeenTouched(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "7.40", "398.500", "2150")
	logDay(t, r, "2026-12-03", "2026-12-03", "9.60", "402.000", "2600")

	result := r.Verify()
	if !result.OK {
		t.Fatalf("a chain nobody touched did not verify: %s", result.Problem)
	}
	if result.Checked != 3 || result.BreakSeq != 0 || len(result.Unverifiable) != 0 {
		t.Fatalf("unexpected result %+v", result)
	}
	if !strings.Contains(result.Summary, "all 3 entries") {
		t.Errorf("summary = %q", result.Summary)
	}
	if r.Entries[0].PrevHash != genesisHash {
		t.Errorf("the first entry should chain to the genesis marker, got %q", r.Entries[0].PrevHash)
	}
	if r.Entries[1].PrevHash != r.Entries[0].Hash {
		t.Error("entry 2 does not chain to entry 1")
	}
}

// This is the test that earns the words: a stored entry is serialised, a value
// inside the serialised form is changed, it is loaded back, and verify has to
// name the entry that was changed.
func TestVerifyNamesTheEntryThatWasMutatedInTheSavedFile(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "9.80", "398.500", "2150")
	logDay(t, r, "2026-12-03", "2026-12-03", "7.10", "402.000", "2050")

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	// Somebody edits the data file to make an excursion look like a good day.
	tampered := strings.Replace(string(raw), `"9.80"`, `"7.80"`, 1)
	if tampered == string(raw) {
		t.Fatal("the test did not find the value it meant to change")
	}

	loaded := New()
	if err := json.Unmarshal([]byte(tampered), loaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	loaded.Normalise()

	result := loaded.Verify()
	if result.OK {
		t.Fatal("a changed entry verified as sound")
	}
	if result.BreakSeq != 2 {
		t.Fatalf("verify blamed entry %d, want entry 2", result.BreakSeq)
	}
	if !strings.Contains(result.Problem, "changed since it was written") {
		t.Errorf("problem = %q", result.Problem)
	}
}

func TestVerifyNoticesARemovedEntry(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "7.30", "398.500", "2150")
	logDay(t, r, "2026-12-03", "2026-12-03", "7.10", "402.000", "2050")

	// Cutting the middle entry out is the other way to hide a bad day.
	r.Entries = []Entry{r.Entries[0], r.Entries[2]}
	result := r.Verify()
	if result.OK {
		t.Fatal("a register with an entry cut out verified as sound")
	}
	if result.BreakSeq != 3 {
		t.Fatalf("verify blamed entry %d, want entry 3", result.BreakSeq)
	}
	if !strings.Contains(result.Problem, "removed or reordered") {
		t.Errorf("problem = %q", result.Problem)
	}
}

func TestVerifyNoticesABrokenLink(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "7.30", "398.500", "2150")

	r.Entries[1].PrevHash = strings.Repeat("0", 64)
	result := r.Verify()
	if result.OK || result.BreakSeq != 2 {
		t.Fatalf("unexpected result %+v", result)
	}
	if !strings.Contains(result.Problem, "does not link") {
		t.Errorf("problem = %q", result.Problem)
	}
}

// An entry written under a canonical form this build does not know must be
// reported as one it cannot check — never as a broken chain, which would accuse
// the register's own owner of tampering after a format change.
func TestAnUnknownCanonicalFormCannotBeVerifiedRatherThanBroken(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	logDay(t, r, "2026-12-02", "2026-12-02", "7.30", "398.500", "2150")
	logDay(t, r, "2026-12-03", "2026-12-03", "7.10", "402.000", "2050")

	r.Entries[1].Version = "zld-entry-v9"

	result := r.Verify()
	if !result.OK {
		t.Fatalf("an entry under an unknown canonical form was reported as broken: %s", result.Problem)
	}
	if result.BreakSeq != 0 {
		t.Fatalf("verify blamed entry %d; nothing is broken", result.BreakSeq)
	}
	if len(result.Unverifiable) != 1 || result.Unverifiable[0] != 2 {
		t.Fatalf("unverifiable = %v, want [2]", result.Unverifiable)
	}
	if !strings.Contains(result.Summary, "cannot be verified by this build") {
		t.Errorf("summary = %q — it must say the entry cannot be verified here", result.Summary)
	}
	// The rest of the chain is still checked.
	if result.Checked != 3 {
		t.Errorf("checked = %d, want 3", result.Checked)
	}
}

func TestEveryEntryStoresTheCanonicalFormItWasHashedUnder(t *testing.T) {
	r := testRegister(t)
	e := logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	if e.Version != CanonicalV1 {
		t.Fatalf("entry version = %q, want %q", e.Version, CanonicalV1)
	}
}

func TestCanonicalFormSeparatesFieldsThatCouldBeRearranged(t *testing.T) {
	// Two entries whose free text differs only in where a separator falls must
	// not hash the same.
	base := Entry{
		Version: CanonicalV1, Seq: 1, Point: "etp-outlet",
		ReadingDate: MustParseDate("2026-12-01"), Operator: "A", Remark: "B",
		RecordedAt: at("2026-12-01", 9), PrevHash: genesisHash,
	}
	other := base
	other.Operator = "A\nremark=B"
	other.Remark = ""
	first, err := hashEntry(base)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashEntry(other)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("two different entries hashed to the same value")
	}
}

func TestHashEntryRefusesAnUnknownVersion(t *testing.T) {
	_, err := hashEntry(Entry{Version: "something-else", Seq: 1})
	if err == nil {
		t.Fatal("hashing under an unknown canonical form should fail loudly")
	}
}

func TestLateDaysComesFromTheRecordingClockNotTheAssertedDate(t *testing.T) {
	cases := []struct {
		reading, recorded string
		late              bool
		days              int
	}{
		{"2026-12-01", "2026-12-01", false, 0},
		{"2026-12-01", "2026-12-02", true, 1},
		{"2026-12-01", "2026-12-09", true, 8},
		{"2026-12-01", "2027-01-01", true, 31},
	}
	for _, c := range cases {
		e := Entry{ReadingDate: MustParseDate(c.reading), RecordedAt: at(c.recorded, 11)}
		if e.LoggedLate() != c.late {
			t.Errorf("reading %s recorded %s: LoggedLate = %v, want %v", c.reading, c.recorded, e.LoggedLate(), c.late)
		}
		if e.LateDays() != c.days {
			t.Errorf("reading %s recorded %s: LateDays = %d, want %d", c.reading, c.recorded, e.LateDays(), c.days)
		}
	}
}

func TestVerifyOnAnEmptyRegisterSaysSoRatherThanPassingQuietly(t *testing.T) {
	result := New().Verify()
	if !result.OK || result.Checked != 0 {
		t.Fatalf("unexpected %+v", result)
	}
	if !strings.Contains(result.Summary, "empty") {
		t.Errorf("summary = %q — an empty register must say it is empty, not that everything checks out", result.Summary)
	}
}

func TestRecordedAtRoundTripsThroughJSON(t *testing.T) {
	r := testRegister(t)
	logDay(t, r, "2026-12-01", "2026-12-01", "7.20", "410.000", "2100")
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	loaded := New()
	if err := json.Unmarshal(raw, loaded); err != nil {
		t.Fatal(err)
	}
	loaded.Normalise()
	if !loaded.Verify().OK {
		t.Fatal("a chain that went through a save and a load did not verify — the recording time does not survive the round trip")
	}
	if !loaded.Entries[0].RecordedAt.Equal(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("recorded at %s after the round trip", loaded.Entries[0].RecordedAt)
	}
}
