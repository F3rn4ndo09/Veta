package terceros

import "testing"

func TestComputeDV(t *testing.T) {
	for number, want := range map[string]int{
		"800197268": 4, // DIAN's own NIT
		"900000002": 1, // edge: r == 10 → 11-10
		"900000009": 0, // edge: r < 2
	} {
		if got := ComputeDV(number); got != want {
			t.Errorf("ComputeDV(%s) = %d, want %d", number, got, want)
		}
	}
}

func TestNormalizeNumber(t *testing.T) {
	for _, in := range []string{"800.197.268-4", "800197268", "NIT 800197268"} {
		number, _ := SplitDV(in)
		if number != "800197268" || NormalizeNumber(number) != "800197268" {
			t.Errorf("%q → %q", in, number)
		}
	}
	if _, dv := SplitDV("800.197.268-4"); dv == nil || *dv != 4 {
		t.Errorf("dv = %v, want 4", dv)
	}
	if _, dv := SplitDV("800197268"); dv != nil {
		t.Errorf("dv = %v, want nil", *dv)
	}
	if _, dv := SplitDV("NIT 800197268"); dv != nil {
		t.Errorf("dv = %v, want nil", *dv)
	}
	if got := NormalizeAlphanumeric(" ab-12.3 4 "); got != "AB1234" {
		t.Errorf("alnum = %q", got)
	}
}
