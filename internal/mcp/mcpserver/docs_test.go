package mcpserver

// docs/MCP.md is the user's page for `kubetower mcp`: its links resolve, and
// it names every tool the server lists.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const docsPage = "../../../docs/MCP.md"

var (
	mdLink    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	mdHeading = regexp.MustCompile(`(?m)^#{1,6} +(.+)$`)
)

// anchor is the fragment GitHub gives a heading: lower case, punctuation
// dropped but for hyphens, spaces made hyphens.
func anchor(heading string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(heading)) {
		switch {
		case r == ' ':
			b.WriteRune('-')
		case r == '-' || r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		}
	}
	return b.String()
}

func TestTheMCPPageLinksResolve(t *testing.T) {
	raw, err := os.ReadFile(docsPage)
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	anchors := map[string]bool{}
	for _, m := range mdHeading.FindAllStringSubmatch(page, -1) {
		anchors[anchor(m[1])] = true
	}
	links := mdLink.FindAllStringSubmatch(page, -1)
	if len(links) == 0 {
		t.Fatal("the page links nowhere, so nothing was checked")
	}
	for _, m := range links {
		target := m[1]
		switch {
		case strings.HasPrefix(target, "https://"):
		case strings.HasPrefix(target, "#"):
			if !anchors[target[1:]] {
				t.Errorf("%s: no heading has that anchor", target)
			}
		default:
			path, _, _ := strings.Cut(target, "#")
			if _, err := os.Stat(filepath.Join(filepath.Dir(docsPage), path)); err != nil {
				t.Errorf("%s: %v", target, err)
			}
		}
	}
	for _, from := range []string{"../../../README.md", "../../../CHANGELOG.md"} {
		other, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(other), "](docs/MCP.md)") {
			t.Errorf("%s does not link to docs/MCP.md", filepath.Base(from))
		}
	}
}

func TestTheMCPPageNamesEveryTool(t *testing.T) {
	raw, err := os.ReadFile(docsPage)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := session(t, (&fakeConsole{}).console()).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range listed.Tools {
		if !strings.Contains(string(raw), "| `"+tool.Name+"` |") {
			t.Errorf("docs/MCP.md has no row for %s", tool.Name)
		}
	}
}
