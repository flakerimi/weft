package main

import (
	"os"
	"strings"
	"testing"
)

// Coming next lists what is not built as rows Shipyard reads: one
// "## Not yet true" section, each line in it a row "- **Title** what is
// missing", naming its phase (or that the designs give it none). The page
// keeps every item it listed before it took this shape.
func TestComingNextIsRows(t *testing.T) {
	b, err := os.ReadFile("content/docs/coming-next.md")
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	if n := strings.Count(page, "\n## Not yet true\n"); n != 1 {
		t.Fatalf("content/docs/coming-next.md has ## Not yet true %d times; give it exactly one, holding a row per item", n)
	}
	section := page[strings.Index(page, "\n## Not yet true\n")+len("\n## Not yet true\n"):]
	if end := strings.Index(section, "\n## "); end >= 0 {
		section = section[:end]
	}
	rows := 0
	for _, line := range strings.Split(section, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		rows++
		title, rest, ok := strings.Cut(strings.TrimPrefix(line, "- **"), "** ")
		if !strings.HasPrefix(line, "- **") || !ok || title == "" || rest == "" {
			t.Errorf("content/docs/coming-next.md: %q in Not yet true is not a row; write it as - **Title** what is missing", line)
			continue
		}
		if !strings.Contains(strings.ToLower(rest), "phase") {
			t.Errorf("content/docs/coming-next.md: the row %q names no phase; say its phase, or that the designs give it none", title)
		}
	}
	if rows == 0 {
		t.Error("content/docs/coming-next.md has no row under ## Not yet true; list what is not built there")
	}
	for _, item := range []string{
		"`weft deploy`", "`layouts/`", "`setBase`", "`join=<table_name>`", "a picture on a user", "changing a user's email",
		"`STORAGE=s3`", "signed URLs", "image resizing", "one event bus across several server instances", "`jobs` module", "`i18n` module", "`/api/openapi.json`",
		"CORS in the middleware", "`script-src`", "a budget per page", "through `weft mcp`", "`<Image>`", "actions, environment values", "a development overlay",
		"`Carousel`", "`Marquee`", "`FooterColumns`", "`PageCard`", "`PageColumns`", "`PageList`", "`PageLogos`", "`PricingTable`",
		"`lines.1.qty`", "`GOEXPERIMENT=jsonv2`", "nested object", "`required` or `min`",
	} {
		if !strings.Contains(section, item) {
			t.Errorf("content/docs/coming-next.md's Not yet true no longer lists %s; keep it as a row until it is built", item)
		}
	}
}
