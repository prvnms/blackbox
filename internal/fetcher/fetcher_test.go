package fetcher

import "testing"

func TestParseMetadata(t *testing.T) {
	m := Parse(`<html><head><title>Example &amp; Test</title><meta name="description" content="A page"><meta property="og:site_name" content="Example"></head></html>`)
	if m.Title != "Example & Test" || m.Description != "A page" || m.SiteName != "Example" {
		t.Fatalf("unexpected metadata: %+v", m)
	}
}
