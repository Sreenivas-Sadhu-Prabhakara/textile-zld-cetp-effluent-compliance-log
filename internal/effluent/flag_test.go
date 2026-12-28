package effluent

import (
	"strings"
	"testing"
)

func confirmedLimit(q Quantity, bound Bound, value, ref, clause string) Limit {
	return Limit{
		ID: string(q) + "-" + string(bound), Point: "etp-outlet", Quantity: q, Bound: bound,
		Value: MustParseDecimal(value), ConsentRef: ref, Clause: clause, Confirmed: true, ConfirmedBy: "M. Raja",
	}
}

func TestAnExcursionNamesTheReadingTheLimitTheConsentAndWhetherItIsConfirmed(t *testing.T) {
	limits := []Limit{confirmedLimit(PH, Maximum, "9.00", "TNPCB/CTO/2026/0001", "condition 3(a)")}
	flags := CheckReading(limits, nil, "etp-outlet",
		Reading{Quantity: PH, Value: MustParseDecimal("9.40"), Unit: ""}, MustParseDate("2026-12-01"))

	if len(flags) != 1 {
		t.Fatalf("flags = %d, want 1", len(flags))
	}
	f := flags[0]
	if f.Verdict != VerdictExcursion {
		t.Fatalf("verdict = %q, want an excursion", f.Verdict)
	}
	for _, want := range []string{"9.40", "maximum 9.00", "TNPCB/CTO/2026/0001", "condition 3(a)", "CONFIRMED"} {
		if !strings.Contains(f.Rule, want) {
			t.Errorf("the finding does not mention %q:\n%s", want, f.Rule)
		}
	}
	if !f.Confirmed || !f.HasLimit || f.ConsentRef == "" {
		t.Errorf("the flag does not carry the limit it came from: %+v", f)
	}
}

func TestAMinimumIsCheckedOnTheOtherSide(t *testing.T) {
	limits := []Limit{confirmedLimit(PH, Minimum, "5.50", "TNPCB/CTO/2026/0001", "condition 3(a)")}
	on := MustParseDate("2026-12-01")

	low := CheckReading(limits, nil, "etp-outlet", Reading{Quantity: PH, Value: MustParseDecimal("5.40")}, on)
	if low[0].Verdict != VerdictExcursion {
		t.Errorf("5.40 against a minimum of 5.50: %q", low[0].Verdict)
	}
	exact := CheckReading(limits, nil, "etp-outlet", Reading{Quantity: PH, Value: MustParseDecimal("5.5")}, on)
	if exact[0].Verdict != VerdictWithin {
		t.Errorf("a reading exactly on the limit is not an excursion: %q", exact[0].Verdict)
	}
	above := CheckReading(limits, nil, "etp-outlet", Reading{Quantity: PH, Value: MustParseDecimal("7.0")}, on)
	if above[0].Verdict != VerdictWithin {
		t.Errorf("7.0 against a minimum of 5.50: %q", above[0].Verdict)
	}
}

// The structurally blocking case: an unconfirmed limit gives no verdict in
// either direction, and the finding does not leak the comparison.
func TestAnUnconfirmedLimitBlocksTheVerdictEntirely(t *testing.T) {
	limit := confirmedLimit(PH, Maximum, "9.00", "TNPCB/CTO/2026/0001", "condition 3(a)")
	limit.Confirmed = false
	limit.ConfirmedBy = ""
	on := MustParseDate("2026-12-01")

	for _, value := range []string{"7.20", "9.40"} {
		flags := CheckReading([]Limit{limit}, nil, "etp-outlet", Reading{Quantity: PH, Value: MustParseDecimal(value)}, on)
		f := flags[0]
		if f.Verdict != VerdictUnconfirmed {
			t.Fatalf("pH %s against an unconfirmed limit: verdict %q, want no verdict", value, f.Verdict)
		}
		if !strings.Contains(f.Rule, "NOT CONFIRMED") {
			t.Errorf("the finding does not say the limit is unconfirmed:\n%s", f.Rule)
		}
		if strings.Contains(f.Rule, "EXCURSION") || strings.Contains(f.Rule, "is within") {
			t.Errorf("the finding leaks a verdict it is not entitled to give:\n%s", f.Rule)
		}
		if !strings.Contains(f.Rule, value) || !strings.Contains(f.Rule, "TNPCB/CTO/2026/0001") {
			t.Errorf("the finding must still name the reading and the consent:\n%s", f.Rule)
		}
	}
}

// A reading with no limit against it is the dangerous empty result: it must not
// read as a clean bill of health.
func TestNoLimitRecordedIsNotAllClear(t *testing.T) {
	flags := CheckReading(nil, nil, "etp-outlet",
		Reading{Quantity: TDS, Value: MustParseDecimal("4200"), Unit: "mg/L"}, MustParseDate("2026-12-01"))
	if len(flags) != 1 {
		t.Fatalf("flags = %d, want 1", len(flags))
	}
	f := flags[0]
	if f.Verdict != VerdictNoLimit || f.HasLimit {
		t.Fatalf("verdict = %q, hasLimit = %v", f.Verdict, f.HasLimit)
	}
	if !strings.Contains(f.Rule, "NOT a finding that the reading is within consent") {
		t.Errorf("the finding reads as all clear:\n%s", f.Rule)
	}
	if !strings.Contains(f.Rule, "4200 mg/L") {
		t.Errorf("the finding does not name the reading with its unit:\n%s", f.Rule)
	}
}

func TestALimitAppliesOnlyAtItsPointAndFromItsEffectiveDate(t *testing.T) {
	limit := confirmedLimit(TDS, Maximum, "2100", "TNPCB/CTO/2026/0001", "condition 4")
	limit.EffectiveFrom = MustParseDate("2026-12-01")
	reading := Reading{Quantity: TDS, Value: MustParseDecimal("2500"), Unit: "mg/L"}

	before := CheckReading([]Limit{limit}, nil, "etp-outlet", reading, MustParseDate("2026-11-30"))
	if before[0].Verdict != VerdictNoLimit {
		t.Errorf("a limit applied before its effective date: %q", before[0].Verdict)
	}
	on := CheckReading([]Limit{limit}, nil, "etp-outlet", reading, MustParseDate("2026-12-01"))
	if on[0].Verdict != VerdictExcursion {
		t.Errorf("a limit did not apply on its effective date: %q", on[0].Verdict)
	}
	elsewhere := CheckReading([]Limit{limit}, nil, "cetp-inlet", reading, MustParseDate("2026-12-01"))
	if elsewhere[0].Verdict != VerdictNoLimit {
		t.Errorf("a limit for one point applied at another: %q", elsewhere[0].Verdict)
	}

	// A limit with no point set governs every point.
	everywhere := limit
	everywhere.Point = ""
	any := CheckReading([]Limit{everywhere}, nil, "cetp-inlet", reading, MustParseDate("2026-12-01"))
	if any[0].Verdict != VerdictExcursion {
		t.Errorf("a limit with no point set did not apply: %q", any[0].Verdict)
	}
}

func TestABandIsTwoLimitsAndBothAreReported(t *testing.T) {
	limits := []Limit{
		confirmedLimit(PH, Minimum, "5.50", "TNPCB/CTO/2026/0001", "condition 3(a)"),
		confirmedLimit(PH, Maximum, "9.00", "TNPCB/CTO/2026/0001", "condition 3(a)"),
	}
	flags := CheckReading(limits, nil, "etp-outlet",
		Reading{Quantity: PH, Value: MustParseDecimal("9.40")}, MustParseDate("2026-12-01"))
	if len(flags) != 2 {
		t.Fatalf("flags = %d, want one per limit", len(flags))
	}
	if WorstVerdict(flags) != VerdictExcursion {
		t.Fatalf("the worst verdict across a band is %q", WorstVerdict(flags))
	}
}

// A printed date that ran out before 27 January 2026 lapsed under the rule then
// in force.
func TestALapsedConsentIsSaidSoOnTheFlag(t *testing.T) {
	limits := []Limit{confirmedLimit(PH, Maximum, "9.00", "TNPCB/CTO/2026/0001", "condition 3(a)")}
	consents := []Consent{{Reference: "TNPCB/CTO/2026/0001", Kind: ConsentCTO, ValidTo: MustParseDate("2025-11-30")}}
	flags := CheckReading(limits, consents, "etp-outlet",
		Reading{Quantity: PH, Value: MustParseDecimal("7.20")}, MustParseDate("2025-12-01"))
	if !flags[0].ConsentLapsed {
		t.Fatal("a reading checked against a lapsed consent is not marked")
	}
	if !strings.Contains(flags[0].Rule, "had already run out") {
		t.Errorf("the finding does not say the consent had run out:\n%s", flags[0].Rule)
	}
}

// A printed date on or after 27 January 2026 that has passed is not a lapse:
// the limit still binds, and the finding says to confirm with the Board.
func TestAPassedPrintedDateUnderTheNewRuleKeepsTheLimit(t *testing.T) {
	limits := []Limit{confirmedLimit(PH, Maximum, "9.00", "TNPCB/CTO/2026/0001", "condition 3(a)")}
	read := func(validTo, on string) Flag {
		consents := []Consent{{Reference: "TNPCB/CTO/2026/0001", Kind: ConsentCTO, ValidTo: MustParseDate(validTo)}}
		return CheckReading(limits, consents, "etp-outlet", Reading{Quantity: PH, Value: MustParseDecimal("9.40")}, MustParseDate(on))[0]
	}
	// Last day of the old rule.
	if f := read("2026-01-26", "2026-02-01"); !f.ConsentLapsed || f.ConsentDatePassed {
		t.Errorf("printed 26 January 2026: lapsed %v, date passed %v", f.ConsentLapsed, f.ConsentDatePassed)
	}
	// First day of the new one.
	f := read("2026-01-27", "2026-02-01")
	if f.ConsentLapsed || !f.ConsentDatePassed {
		t.Fatalf("printed 27 January 2026: lapsed %v, date passed %v", f.ConsentLapsed, f.ConsentDatePassed)
	}
	if f.Verdict != VerdictExcursion {
		t.Errorf("the limit stopped binding after the printed date: %s", f.Verdict)
	}
	if strings.Contains(f.Rule, "may no longer be the one that applies") || !strings.Contains(f.Rule, "still applies") || !strings.Contains(f.Rule, "G.S.R. 63(E)") {
		t.Errorf("finding:\n%s", f.Rule)
	}
	// A hazardous waste authorisation still lapses.
	auth := Consent{Reference: "HW/1", Kind: ConsentHazWaste, ValidTo: MustParseDate("2026-06-30")}
	if !auth.LapsedOn(MustParseDate("2026-07-01")) || auth.DatePassedOn(MustParseDate("2026-07-01")) {
		t.Error("a hazardous waste authorisation past its term is not lapsed")
	}
}

func TestWorstVerdictRanksMissingAboveEverything(t *testing.T) {
	order := []Verdict{VerdictNotRequired, VerdictWithin, VerdictNoLimit, VerdictUnconfirmed, VerdictExcursion, VerdictMissing}
	for i := 1; i < len(order); i++ {
		if order[i].Severity() <= order[i-1].Severity() {
			t.Fatalf("%q does not rank above %q", order[i], order[i-1])
		}
	}
	if WorstVerdict(nil) != VerdictNoLimit {
		t.Error("no flags at all should read as nothing to check against, not as within limit")
	}
	mixed := []Flag{{Verdict: VerdictWithin}, {Verdict: VerdictUnconfirmed}, {Verdict: VerdictWithin}}
	if WorstVerdict(mixed) != VerdictUnconfirmed {
		t.Error("one unconfirmed limit in a day does not block the day's verdict")
	}
}
