package terceros

import "testing"

func TestComputeDV(t *testing.T) {
	for number, want := range map[string]int{
		"800197268": 4, // DIAN's own NIT
		"900000002": 1, // r = 1 → r < 2 branch (DV = r)
		"900000009": 0, // r = 0 → r < 2 branch
		// r = 10 → 11-r branch. Hand check: reversed digits 4,0,…,0,8 with
		// weights 3,…,41: 4*3 + 8*41 = 340; 340 mod 11 = 10; DV = 1.
		"800000004": 1,
	} {
		got, err := ComputeDV(number)
		if err != nil || got != want {
			t.Errorf("ComputeDV(%s) = %d, %v, want %d", number, got, err, want)
		}
	}
	for _, bad := range []string{"", "80A", "1234567890123456", "800.197"} {
		if _, err := ComputeDV(bad); err == nil {
			t.Errorf("ComputeDV(%q) accepted", bad)
		}
	}
}

func TestParseNumber(t *testing.T) {
	ok := []struct {
		t        DocType
		in, want string
		dv       int // -1 = none
	}{
		{DocNIT, "800.197.268-4", "800197268", 4},
		{DocNIT, "800197268", "800197268", -1},
		{DocNIT, "NIT 800197268", "800197268", -1},
		{DocNIT, "N.I.T. 800.197.268-4", "800197268", 4},
		{DocNIT, "0800197268", "800197268", -1},
		{DocCedulaCiudadania, "cc: 1.234.567", "1234567", -1},
		{DocPasaporte, " ab-12.3 4 ", "AB1234", -1},
	}
	for _, c := range ok {
		got, dv, err := ParseNumber(c.t, c.in)
		if err != nil || got != c.want || (c.dv < 0) != (dv == nil) || (dv != nil && *dv != c.dv) {
			t.Errorf("%s %q → %q %v %v", c.t, c.in, got, dv, err)
		}
	}
	for _, c := range []struct {
		t  DocType
		in string
	}{
		{DocNIT, "0"}, {DocNIT, "000"}, {DocNIT, "ABC123"}, {DocNIT, "12abc34"}, {DocNIT, "1e5"},
		{DocNIT, "CC 800197268"}, {DocNIT, "NIT"}, {DocTarjetaExtranjeria, "NIT 123"},
		{DocPasaporte, "AB=1"}, {DocPasaporte, "AB<1"}, {DocPasaporte, ""},
	} {
		if got, _, err := ParseNumber(c.t, c.in); err == nil {
			t.Errorf("%s %q accepted as %q", c.t, c.in, got)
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
