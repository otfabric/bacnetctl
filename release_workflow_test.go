// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Release workflow offers only bumps that tag the commit it builds. The shared
// workflow's "none" builds the commit of the run and publishes it as the latest existing
// tag, without comparing the two.
func TestReleaseWorkflowBumps(t *testing.T) {
	data, err := os.ReadFile(".github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^ +options:\n((?: +- .+\n)+)`).FindAllStringSubmatch(string(data), -1)
	if len(m) != 1 {
		t.Fatalf("%d option lists in release.yml, want 1", len(m))
	}
	var got []string
	for line := range strings.Lines(m[0][1]) {
		got = append(got, strings.Trim(strings.TrimPrefix(strings.TrimSpace(line), "- "), `"'`))
	}
	if want := []string{"patch", "minor", "major"}; !slices.Equal(got, want) {
		t.Errorf("bump options %v, want %v", got, want)
	}
}
