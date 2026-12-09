package main

import (
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/modfile"
)

func TestRetractedSkipsSingleVersionsAndRanges(t *testing.T) {
	mod, err := modfile.ParseLax("go.mod", []byte("module example.com/m\n\nretract (\n\tv1.5.0\n\t[v1.2.0, v1.2.3]\n)\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{"v1.5.0": true, "v1.5.1": false, "v1.2.0": true, "v1.2.2": true, "v1.2.3": true, "v1.2.4": false, "v1.1.9": false}
	for v, want := range cases {
		if got := retracted(mod, v); got != want {
			t.Errorf("retracted(%s) = %v, want %v", v, got, want)
		}
	}
}

func TestGoMinor(t *testing.T) {
	if goMinor("go1.27.5") != goMinor("go1.27.0") {
		t.Error("patch releases of one minor must compare equal")
	}
	if goMinor("go1.28.0") == goMinor("go1.27.5") {
		t.Error("a new minor must compare different")
	}
}

func TestActionHoldsYoungReleases(t *testing.T) {
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	cases := []struct {
		name string
		row  row
		want string
	}{
		{"current", row{current: "v1.0.0", latest: release{"v1.0.0", now.Add(-30 * day)}, pick: release{version: "v1.0.0"}}, "up to date"},
		{"old enough", row{current: "v1.0.0", latest: release{"v1.1.0", now.Add(-8 * day)}, pick: release{"v1.1.0", now.Add(-8 * day)}}, "update to v1.1.0"},
		{"too young", row{current: "v1.0.0", latest: release{"v1.1.0", now.Add(-2 * day)}, pick: release{version: "v1.0.0"}}, "wait: v1.1.0 is 2 days old, update after 2026-12-15"},
		{"older one eligible", row{current: "v1.0.0", latest: release{"v1.2.0", now.Add(-1 * day)}, pick: release{"v1.1.0", now.Add(-9 * day)}}, "update to v1.1.0; v1.2.0 after 2026-12-16"},
		{"retracted with nothing newer", row{current: "v1.5.0", latest: release{"v1.5.0", now.Add(-30 * day)}, pick: release{version: "v1.5.0"}, pulled: true}, "retracted by its maintainer; nothing newer exists, downgrade to an earlier release"},
		{"retracted with a fix", row{current: "v1.5.0", latest: release{"v1.5.1", now.Add(-9 * day)}, pick: release{"v1.5.1", now.Add(-9 * day)}, pulled: true}, "retracted by its maintainer; update to v1.5.1"},
		{"young major", row{current: "v3.0.0", latest: release{"v3.0.0", now}, pick: release{version: "v3.0.0"}, major: &major{path: "m/v4", latest: release{"v4.1.0", now}, oldest: release{"v4.0.0", now.Add(-3 * day)}}}, "v4.0.0 eligible 2026-12-14"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := action(now, tc.row); !strings.Contains(got, tc.want) {
				t.Errorf("action = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}
