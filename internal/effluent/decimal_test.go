package effluent

import (
	"encoding/json"
	"testing"
)

func TestParseDecimalKeepsExactlyWhatWasTyped(t *testing.T) {
	cases := []struct {
		in    string
		out   string
		scale uint8
	}{
		{"7.25", "7.25", 2},
		{"7.20", "7.20", 2},
		{"7.2", "7.2", 1},
		{"9", "9", 0},
		{"0", "0", 0},
		{"0.1", "0.1", 1},
		{"412.500", "412.500", 3},
		{"-3.5", "-3.5", 1},
		{"+6.8", "6.8", 1},
		{".5", "0.5", 1},
		{"  14  ", "14", 0},
		{"2450.75", "2450.75", 2},
	}
	for _, c := range cases {
		got, err := ParseDecimal(c.in)
		if err != nil {
			t.Fatalf("ParseDecimal(%q): %v", c.in, err)
		}
		if got.String() != c.out {
			t.Errorf("ParseDecimal(%q).String() = %q, want %q", c.in, got.String(), c.out)
		}
		if got.Scale() != c.scale {
			t.Errorf("ParseDecimal(%q).Scale() = %d, want %d", c.in, got.Scale(), c.scale)
		}
	}
}

func TestParseDecimalRefusesWhatIsNotANumber(t *testing.T) {
	for _, in := range []string{"", "   ", "abc", "7.2.5", "1,250", "7e3", "7.", "-", "+", "7 5", "1.2345678", "99999999999999999999"} {
		if got, err := ParseDecimal(in); err == nil {
			t.Errorf("ParseDecimal(%q) = %s, want an error", in, got.String())
		}
	}
}

func TestDecimalComparesAcrossScales(t *testing.T) {
	// 7.2 and 7.20 are the same reading typed two ways, and a limit of 9.00
	// must compare equal to a reading of 9 — a float would not promise either.
	cases := []struct {
		left, right string
		want        int
	}{
		{"7.2", "7.20", 0},
		{"9", "9.00", 0},
		{"7.2", "7.25", -1},
		{"9.01", "9.00", 1},
		{"0", "0.000", 0},
		{"2450.75", "2450.750", 0},
		{"0.1", "0.2", -1},
		{"-1.5", "0", -1},
	}
	for _, c := range cases {
		left := MustParseDecimal(c.left)
		right := MustParseDecimal(c.right)
		if got := left.Cmp(right); got != c.want {
			t.Errorf("%s.Cmp(%s) = %d, want %d", c.left, c.right, got, c.want)
		}
		if got := right.Cmp(left); got != -c.want {
			t.Errorf("%s.Cmp(%s) = %d, want %d", c.right, c.left, got, -c.want)
		}
	}
}

func TestDecimalSurvivesJSONAsAString(t *testing.T) {
	// 0.1 + 0.2 is the classic float failure; here the point is simply that the
	// number comes back as the same digits, written as a JSON string rather
	// than a JSON number that a reader would parse through a float.
	in := MustParseDecimal("2450.75")
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if string(raw) != `"2450.75"` {
		t.Fatalf("marshalled as %s, want a JSON string", raw)
	}
	var back Decimal
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if back.Cmp(in) != 0 || back.String() != in.String() {
		t.Fatalf("round trip gave %s, want %s", back.String(), in.String())
	}
}

func TestDecimalReadsABareJSONNumberFromAHandEditedFile(t *testing.T) {
	var d Decimal
	if err := json.Unmarshal([]byte("7.25"), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if d.String() != "7.25" {
		t.Fatalf("got %s, want 7.25", d.String())
	}
	var bad Decimal
	if err := json.Unmarshal([]byte(`"not a number"`), &bad); err == nil {
		t.Fatal("a value that is not a number should refuse to load, not become nought")
	}
}

func TestDecimalEmptyStringIsNotNought(t *testing.T) {
	// An empty value loads as the zero Decimal, which is why the server skips
	// blank readings before they ever reach the register: a blank flow field
	// must never be stored as nought discharge.
	var d Decimal
	if err := json.Unmarshal([]byte(`""`), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !d.IsZero() {
		t.Fatalf("got %s, want the zero decimal", d.String())
	}
}
