package httpapi

import "testing"

func TestParseByteRange(t *testing.T) {
	cases := []struct {
		header    string
		size      int64
		wantStart int64
		wantEnd   int64
		wantOK    bool
	}{
		{"bytes=0-4", 100, 0, 5, true},
		{"bytes=10-19", 100, 10, 20, true},
		{"bytes=90-200", 100, 90, 100, true},
		{"bytes=0-", 100, 0, 100, true},
		{"bytes=-10", 100, 90, 100, true},
		{"bytes=-200", 100, 0, 100, true},
		{"bytes=50-49", 100, 0, 0, false},
		{"bytes=100-", 100, 0, 0, false},
		{"bytes=0-1,5-6", 100, 0, 0, false},
		{"items=0-4", 100, 0, 0, false},
	}
	for _, c := range cases {
		start, end, ok := parseByteRange(c.header, c.size)
		if ok != c.wantOK {
			t.Errorf("parseByteRange(%q, %d) ok=%v, want %v", c.header, c.size, ok, c.wantOK)
			continue
		}
		if ok && (start != c.wantStart || end != c.wantEnd) {
			t.Errorf("parseByteRange(%q, %d) = (%d,%d), want (%d,%d)", c.header, c.size, start, end, c.wantStart, c.wantEnd)
		}
	}
}
