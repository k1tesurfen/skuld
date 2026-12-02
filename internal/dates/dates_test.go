package dates

import (
	"testing"
	"time"
)

var now = time.Date(2026, 12, 2, 15, 0, 0, 0, time.Local) // Wednesday

func TestParse(t *testing.T) {
	cases := map[string]string{
		"today": "2026-12-02", "heute": "2026-12-02", "tomorrow": "2026-12-03", "morgen": "2026-12-03",
		"fri": "2026-12-04", "friday": "2026-12-04", "Fr": "2026-12-04", "wed": "2026-12-09", "mon": "2026-12-07",
		"+3": "2026-12-05", "+2w": "2026-12-16", "+0": "2026-12-02",
		"12.12.": "2026-12-12", "12.12": "2026-12-12", "1.3.": "2027-03-01", "2.12.": "2026-12-02",
		"1.12.": "2027-12-01", "24.12.2027": "2027-12-24", "24.12.27": "2027-12-24",
		"2026-12-12": "2026-12-12",
		"none":       "", "": "", "-": "",
	}
	for in, want := range cases {
		got, err := Parse(in, now)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"soon", "31.2.", "13.13.", "2026-13-01", "f"} {
		if got, err := Parse(bad, now); err == nil {
			t.Errorf("Parse(%q) = %q, want error", bad, got)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := map[string]string{
		"2026-12-02": "today", "2026-12-03": "tomorrow", "2026-12-01": "yesterday",
		"2026-12-12": "Sat 12 Dec", "2028-01-05": "5 Jan 2028", "": "",
	}
	for in, want := range cases {
		if got := Format(in, now); got != want {
			t.Errorf("Format(%q) = %q, want %q", in, got, want)
		}
	}
	ts := time.Date(2026, 12, 2, 9, 30, 0, 0, time.Local).Format(time.RFC3339)
	if got := Format(ts, now); got != "today 09:30" {
		t.Errorf("Format(timestamp) = %q", got)
	}
}
