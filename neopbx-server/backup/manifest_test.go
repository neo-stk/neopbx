package backup

import "testing"

func TestTheClientToolsGetTheAddressWithoutPasswordAndWithTheSchema(t *testing.T) {
	t.Parallel()
	c, err := splitPostgresDSN("postgres://neopbx:pa%20ss@db:5432/pbx?sslmode=disable&search_path=t_one")
	if err != nil {
		t.Fatal(err)
	}
	if c.password != "pa ss" {
		t.Errorf("password %q", c.password)
	}
	if want := "postgres://neopbx@db:5432/pbx?options=-c%20search_path%3Dt_one&sslmode=disable"; c.dsn != want {
		t.Errorf("address\n got %s\nwant %s", c.dsn, want)
	}
}

func TestVersionsCompare(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"0.0.29", "0.0.30", -1, true}, {"1.2.0", "1.10.0", -1, true}, {"2.0.0", "1.99.99", 1, true},
		{"0.0.29-dev", "0.0.29", 0, true}, {"dev", "0.0.29", 0, false},
	}
	for _, c := range cases {
		got, ok := compareVersions(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("%s vs %s: %d %v", c.a, c.b, got, ok)
		}
	}
}
