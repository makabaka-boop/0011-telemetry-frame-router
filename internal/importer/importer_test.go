package importer

import "testing"

func TestParseFloat(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"23.5", 23.5, true},
		{"-1.5", -1.5, true},
		{"abc", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, err := parseFloat(c.in)
		if c.ok {
			if err != nil || got != c.want {
				t.Errorf("parseFloat(%q) = %v, %v; want %v, nil", c.in, got, err, c.want)
			}
		} else if err == nil {
			t.Errorf("parseFloat(%q) = %v, want error", c.in, got)
		}
	}
}

func TestItoa(t *testing.T) {
	cases := map[int]string{0: "0", 1: "1", 10: "10", -5: "-5", 123: "123"}
	for in, want := range cases {
		if got := itoa(in); got != want {
			t.Errorf("itoa(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestAppendFailure(t *testing.T) {
	var errs []string
	errs = appendFailure(errs, 0, "bad row")
	if len(errs) != 1 || errs[0] != "1: bad row" {
		t.Fatalf("appendFailure = %v, want [1: bad row]", errs)
	}
}
