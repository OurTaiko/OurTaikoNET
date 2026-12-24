package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The deploy workflow restarts this program only when cmd/duo, internal/duo or
// internal/multiplay changed. A package of this module outside those would change it without
// the workflow knowing.
func TestDuoDependsOnNothingElseOfThisModule(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		rest, ours := strings.CutPrefix(pkg, "ourtaiko.dev/net/")
		if ours && !strings.HasPrefix(rest, "cmd/duo") && !strings.HasPrefix(rest, "internal/duo") && !strings.HasPrefix(rest, "internal/multiplay") {
			t.Errorf("cmd/duo depends on %s: add its path to the duo part of deploy/changed-parts.sh, or do without it", pkg)
		}
	}
}
