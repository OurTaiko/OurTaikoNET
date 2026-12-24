package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The deploy workflow restarts this program only when cmd/world, internal/world, internal/duo or
// internal/multiplay changed. A package of this module outside those would change it without
// the workflow knowing.
func TestWorldDependsOnNothingElseOfThisModule(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range strings.Fields(string(out)) {
		rest, ours := strings.CutPrefix(pkg, "ourtaiko.dev/net/")
		if !ours {
			continue
		}
		// With its slash: internal/worldadmin is the site's.
		known := false
		for _, of := range []string{"cmd/world/", "internal/world/", "internal/duo/", "internal/multiplay/"} {
			known = known || strings.HasPrefix(rest+"/", of)
		}
		if !known {
			t.Errorf("cmd/world depends on %s: add its path to the world part of deploy/changed-parts.sh, or do without it", pkg)
		}
	}
}
