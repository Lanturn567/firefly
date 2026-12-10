package app

import "testing"

func TestEqualSplit(t *testing.T) {
	a := "00000000-0000-0000-0000-000000000001"
	b := "00000000-0000-0000-0000-000000000002"
	c := "00000000-0000-0000-0000-000000000003"
	rows, err := EqualSplit(100, []string{c, a, b})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].UserID != a || rows[0].Amount != 34 || rows[1].Amount != 33 || rows[2].Amount != 33 {
		t.Fatal(rows)
	}
	for _, tc := range []struct {
		n   int64
		ids []string
	}{{2, []string{a, b, c}}, {100, []string{a, a}}, {0, []string{a}}, {MaxAmount + 1, []string{a}}} {
		if _, err := EqualSplit(tc.n, tc.ids); err == nil {
			t.Fatalf("accepted invalid split: %+v", tc)
		}
	}
}
