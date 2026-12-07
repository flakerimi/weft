package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// docs/PRD.md is the one place that says what Weft is for, promises and
// lacks (the owner's decision of 2026-12-07): docs/roadmap.md and
// docs/feedback.md are folded into it, and nothing points to them.
func TestOnePRD(t *testing.T) {
	b, err := os.ReadFile("../docs/PRD.md")
	if err != nil {
		t.Fatalf("docs/PRD.md: %v; write it, the one place that says what Weft promises and lacks", err)
	}
	prd := string(b)
	if !strings.HasPrefix(prd, "# Weft\n") {
		t.Error("docs/PRD.md does not open with # Weft; a PRD's first line is its product's name as a level-one heading")
	}
	at := -1
	for _, h := range []string{"\n## Why\n", "\n## Not doing\n", "\n## How it is built\n", "\n## Not yet true\n"} {
		i := strings.Index(prd, h)
		if i < 0 {
			t.Errorf("docs/PRD.md has no %q; a PRD has # Weft, ## Why, ## Not doing, ## How it is built and ## Not yet true, in that order", strings.TrimSpace(h))
			continue
		}
		if i < at {
			t.Errorf("docs/PRD.md has %q out of order; put # Weft, ## Why, ## Not doing, ## How it is built and ## Not yet true in that order", strings.TrimSpace(h))
		}
		at = i
	}
	if n := strings.Count(prd, "\n## Not yet true\n"); n > 1 {
		t.Errorf("docs/PRD.md has ## Not yet true %d times; keep one", n)
	}

	for _, gone := range []string{"../docs/roadmap.md", "../docs/feedback.md"} {
		if _, err := os.Stat(gone); err == nil {
			t.Errorf("%s still exists; docs/PRD.md replaces it, so remove it with git rm", strings.TrimPrefix(gone, "../"))
		}
	}

	old := regexp.MustCompile(`docs/(roadmap|feedback)\.md`)
	files := filesUnder(t, "../skills", "content")
	for _, f := range []string{"../README.md", "../AGENTS.md", "../CHANGELOG.md"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		files[f] = string(b)
	}
	for path, text := range files {
		if m := old.FindString(text); m != "" {
			t.Errorf("%s points to %s, which docs/PRD.md replaced; point it to docs/PRD.md", strings.TrimPrefix(path, "../"), m)
		}
	}

	agents := files["../AGENTS.md"]
	if !strings.Contains(agents, "docs/PRD.md") || !strings.Contains(agents, "yard ") {
		t.Error("AGENTS.md does not name docs/PRD.md and Shipyard's yard; say that work is planned there and recorded with yard")
	}
	if strings.Contains(agents, "coordinated in `coord.md`") {
		t.Error("AGENTS.md still says work is coordinated in coord.md; coord.md is frozen since 2026-12-07, so say Shipyard records the work")
	}
}
