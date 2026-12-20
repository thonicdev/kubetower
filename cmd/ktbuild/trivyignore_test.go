package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"
)

// The release scan accepts a finding only through .trivyignore.yaml, and only
// one that names the upstream binaries it covers, says why, and expires (#719).
// An entry with no paths would hide the same finding in the console's own
// binary; one with no date would keep the gate open after upstream ships a fix.
//
// release.yml is outside the image's build context, so this skips there.
func TestTheReleaseScanAcceptsOnlyDatedFindingsOnTheTools(t *testing.T) {
	release, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if os.IsNotExist(err) {
		t.Skip("release.yml is not in this tree (the image's build context excludes .github)")
	}
	if err != nil {
		t.Fatal(err)
	}
	ignore, err := os.ReadFile(filepath.Join("..", "..", ".trivyignore.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range scanIgnoreProblems(ignore, release) {
		t.Error(problem)
	}

	goodIgnore := `vulnerabilities:
  - id: CVE-2026-97044
    paths:
      - usr/local/bin/helm
      - usr/local/bin/kubectl
    statement: >-
      a reason
    expired_at: 2027-01-31
`
	goodRelease := `jobs:
  image:
    steps:
      - uses: aquasecurity/trivy-action@0000
        with:
          image-ref: x
          exit-code: '1'
          severity: HIGH,CRITICAL
          trivyignores: .trivyignore.yaml
`
	for _, tc := range []struct {
		name            string
		ignore, release string
		refused         bool
	}{
		{"as it should be", goodIgnore, goodRelease, false},
		{"the scan does not read the file", goodIgnore, strings.Replace(goodRelease, "          trivyignores: .trivyignore.yaml\n", "", 1), true},
		{"the scan reads another file", goodIgnore, strings.Replace(goodRelease, ": .trivyignore.yaml", ": .trivyignore", 1), true},
		{"the scan no longer fails", goodIgnore, strings.Replace(goodRelease, "exit-code: '1'", "exit-code: '0'", 1), true},
		{"no date", strings.Replace(goodIgnore, "    expired_at: 2027-01-31\n", "", 1), goodRelease, true},
		{"a date that is not one", strings.Replace(goodIgnore, "2027-01-31", "soon", 1), goodRelease, true},
		{"no reason", strings.Replace(goodIgnore, "    statement: >-\n      a reason\n", "    statement: \"\"\n", 1), goodRelease, true},
		{"no paths", strings.Replace(goodIgnore, "    paths:\n      - usr/local/bin/helm\n      - usr/local/bin/kubectl\n", "", 1), goodRelease, true},
		{"the console's binary", strings.Replace(goodIgnore, "usr/local/bin/kubectl", "usr/local/bin/kubetower", 1), goodRelease, true},
		{"not a CVE", strings.Replace(goodIgnore, "CVE-2026-97044", "GHSA-xxxx", 1), goodRelease, true},
		{"the same CVE twice", goodIgnore + strings.TrimPrefix(goodIgnore, "vulnerabilities:\n"), goodRelease, true},
		{"by package rather than by finding", strings.Replace(goodIgnore, "    paths:", "    purls:\n      - pkg:golang/stdlib\n    paths:", 1), goodRelease, true},
		{"misconfigurations too", goodIgnore + "misconfigurations:\n  - id: AVD-DS-0002\n", goodRelease, true},
	} {
		if refused := len(scanIgnoreProblems([]byte(tc.ignore), []byte(tc.release))) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused,
				scanIgnoreProblems([]byte(tc.ignore), []byte(tc.release)))
		}
	}
}

// ignorablePaths are the only files a finding may be accepted in: the two
// command-line tools the image takes as upstream builds them.
var ignorablePaths = map[string]bool{
	"usr/local/bin/helm":    true,
	"usr/local/bin/kubectl": true,
}

var cveID = regexp.MustCompile(`^CVE-[0-9]{4}-[0-9]+$`)

func scanIgnoreProblems(ignore, release []byte) []string {
	var problems []string

	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Uses string            `json:"uses"`
				With map[string]string `json:"with"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := yaml.Unmarshal(release, &workflow); err != nil {
		return []string{"release.yml: " + err.Error()}
	}
	scans := 0
	for _, step := range workflow.Jobs["image"].Steps {
		if !strings.HasPrefix(step.Uses, "aquasecurity/trivy-action@") {
			continue
		}
		scans++
		if step.With["exit-code"] != "1" {
			problems = append(problems, "release.yml's image scan does not fail on a finding")
		}
		if step.With["trivyignores"] != ".trivyignore.yaml" {
			problems = append(problems, fmt.Sprintf("release.yml's image scan reads %q, not .trivyignore.yaml", step.With["trivyignores"]))
		}
	}
	if scans != 1 {
		problems = append(problems, fmt.Sprintf("release.yml's image job has %d trivy scans, not 1", scans))
	}

	var doc map[string]any
	if err := yaml.Unmarshal(ignore, &doc); err != nil {
		return append(problems, ".trivyignore.yaml: "+err.Error())
	}
	for key := range doc {
		if key != "vulnerabilities" {
			problems = append(problems, ".trivyignore.yaml has a "+key+" section; only vulnerabilities are accepted")
		}
	}
	entries, _ := doc["vulnerabilities"].([]any)
	seen := map[string]bool{}
	for i, raw := range entries {
		entry, _ := raw.(map[string]any)
		id, _ := entry["id"].(string)
		where := fmt.Sprintf(".trivyignore.yaml entry %d (%s)", i, id)
		if !cveID.MatchString(id) {
			problems = append(problems, where+": the id is not a CVE")
		}
		if seen[id] {
			problems = append(problems, where+": listed twice")
		}
		seen[id] = true
		var keys []string
		for key := range entry {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != "expired_at,id,paths,statement" {
			problems = append(problems, where+": has "+strings.Join(keys, ",")+", not exactly id, paths, statement and expired_at")
		}
		if s, _ := entry["statement"].(string); strings.TrimSpace(s) == "" {
			problems = append(problems, where+": gives no reason")
		}
		if d, _ := entry["expired_at"].(string); d == "" {
			problems = append(problems, where+": does not expire")
		} else if _, err := time.Parse("2006-01-02", d); err != nil {
			problems = append(problems, where+": expired_at is not a date: "+d)
		}
		paths, _ := entry["paths"].([]any)
		if len(paths) == 0 {
			problems = append(problems, where+": names no binary, so it would hide the finding in the console's own")
		}
		for _, p := range paths {
			if s, _ := p.(string); !ignorablePaths[s] {
				problems = append(problems, fmt.Sprintf("%s: covers %v, not only helm or kubectl", where, p))
			}
		}
	}
	if len(entries) == 0 {
		problems = append(problems, ".trivyignore.yaml lists no vulnerability")
	}
	return problems
}
