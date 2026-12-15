package effluent

import (
	"strings"
	"testing"
)

func TestParseQuantityRefusesAnythingItDoesNotKnow(t *testing.T) {
	for _, in := range []string{"ph", "PH", " pH ", "flow", "tds"} {
		if _, err := ParseQuantity(in); err != nil {
			t.Errorf("ParseQuantity(%q): %v", in, err)
		}
	}
	// A select element whose placeholder lost its value attribute submits its
	// own label text. That has to be refused here rather than stored as a
	// parameter no limit will ever match.
	for _, in := range []string{"", "— choose a parameter —", "COD", "every parameter", "all"} {
		if got, err := ParseQuantity(in); err == nil {
			t.Errorf("ParseQuantity(%q) = %q, want an error", in, got)
		}
	}
}

func TestValidateValueRefusesPHOutsideTheScale(t *testing.T) {
	for _, in := range []string{"-0.01", "-1", "14.01", "15", "140"} {
		err := ValidateValue(PH, MustParseDecimal(in))
		if err == nil {
			t.Errorf("pH %s was accepted; it is outside the 0 to 14 scale", in)
			continue
		}
		if !strings.Contains(err.Error(), "0 to 14") {
			t.Errorf("pH %s: %v — the message should say what the scale is", in, err)
		}
	}
	for _, in := range []string{"0", "0.00", "7", "7.25", "9.5", "14", "14.00"} {
		if err := ValidateValue(PH, MustParseDecimal(in)); err != nil {
			t.Errorf("pH %s was refused: %v", in, err)
		}
	}
}

func TestValidateValueRefusesNegativeFlowAndTDS(t *testing.T) {
	for _, q := range []Quantity{Flow, TDS} {
		if err := ValidateValue(q, MustParseDecimal("-0.001")); err == nil {
			t.Errorf("%s accepted a negative value", q)
		}
		if err := ValidateValue(q, MustParseDecimal("0")); err != nil {
			t.Errorf("%s refused nought: %v", q, err)
		}
		// There is no invented upper bound: a large flow is a big day, not an
		// impossible reading, and the tool does not guess a ceiling.
		if err := ValidateValue(q, MustParseDecimal("999999.999")); err != nil {
			t.Errorf("%s refused a large but possible value: %v", q, err)
		}
	}
}

func TestValidateValueRefusesAnUnknownQuantity(t *testing.T) {
	if err := ValidateValue(Quantity("cod"), MustParseDecimal("250")); err == nil {
		t.Fatal("an unknown parameter should be refused, not stored")
	}
}

func TestUnitsTravelWithTheNumber(t *testing.T) {
	if got := PH.WithUnit(MustParseDecimal("9.40")); got != "9.40" {
		t.Errorf("pH rendered as %q; pH is unitless", got)
	}
	if got := Flow.WithUnit(MustParseDecimal("412.500")); got != "412.500 m³" {
		t.Errorf("flow rendered as %q", got)
	}
	if got := TDS.WithUnit(MustParseDecimal("2100")); got != "2100 mg/L" {
		t.Errorf("TDS rendered as %q", got)
	}
}

func TestParametersAreACopy(t *testing.T) {
	first := Parameters()
	first[0].Label = "tampered"
	if Parameters()[0].Label == "tampered" {
		t.Fatal("Parameters() handed out the package's own slice")
	}
}
