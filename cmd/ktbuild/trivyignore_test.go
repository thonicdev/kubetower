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
// one that names the upstream binaries it covers, says why, and expires within
// maxIgnoreDays (#719). The scan itself keeps the settings it fails on.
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
	for _, problem := range scanIgnoreProblems(ignore, release, time.Now()) {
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
	today := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	goodRelease := `jobs:
  image:
    steps:
      - uses: aquasecurity/trivy-action@0000
        env:
          TRIVY_IMAGE_SRC: docker
        with:
          image-ref: x
          exit-code: '1'
          severity: HIGH,CRITICAL
          ignore-unfixed: true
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
		{"the scan reads CRITICAL only", goodIgnore, strings.Replace(goodRelease, "severity: HIGH,CRITICAL", "severity: CRITICAL", 1), true},
		{"the scan skips files", goodIgnore, strings.Replace(goodRelease, "          image-ref: x\n", "          image-ref: x\n          skip-files: usr/local/bin/helm\n", 1), true},
		{"TRIVY_ on the workflow", goodIgnore, "env:\n  TRIVY_SKIP_FILES: usr/local/bin/helm\n" + goodRelease, true},
		{"TRIVY_ on the image job", goodIgnore, strings.Replace(goodRelease, "  image:\n", "  image:\n    env:\n      TRIVY_SKIP_FILES: usr/local/bin/helm\n", 1), true},
		{"TRIVY_ written by an earlier step", goodIgnore, strings.Replace(goodRelease, "    steps:\n",
			"    steps:\n      - run: echo \"TRIVY_SKIP_FILES=x\" >> \"$GITHUB_ENV\"\n", 1), true},
		{"another variable on the image job", goodIgnore, strings.Replace(goodRelease, "  image:\n", "  image:\n    env:\n      KT_X: y\n", 1), false},
		{"the scan narrowed through its environment", goodIgnore, strings.Replace(goodRelease, "          TRIVY_IMAGE_SRC: docker\n", "          TRIVY_IMAGE_SRC: docker\n          TRIVY_SEVERITY: CRITICAL\n", 1), true},
		{"a date far ahead", strings.Replace(goodIgnore, "2027-01-31", "2099-12-31", 1), goodRelease, true},
		{"a date just past the bound", strings.Replace(goodIgnore, "2027-01-31", "2027-03-23", 1), goodRelease, true},
		{"a date at the bound", strings.Replace(goodIgnore, "2027-01-31", "2027-03-22", 1), goodRelease, false},
		{"a date already past", strings.Replace(goodIgnore, "2027-01-31", "2026-12-01", 1), goodRelease, false},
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
		if refused := len(scanIgnoreProblems([]byte(tc.ignore), []byte(tc.release), today)) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused,
				scanIgnoreProblems([]byte(tc.ignore), []byte(tc.release), today))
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

// scanSettings are the inputs the release scan may set, and the value each
// must hold where one is fixed: any other input (skip-files, skip-dirs,
// vuln-type, scanners, ignore-policy...) can narrow what it fails on.
var scanSettings = map[string]string{
	"image-ref":      "",
	"format":         "",
	"exit-code":      "1",
	"severity":       "HIGH,CRITICAL",
	"ignore-unfixed": "true",
	"trivyignores":   ".trivyignore.yaml",
}

// maxIgnoreDays bounds how far ahead an accepted finding may expire, counted
// from the day the test runs. The policy, as .trivyignore.yaml states it: an
// expired entry is removed by taking a fixed upstream release; its date is
// moved only while no fixed release exists, by a reviewed change, and never
// further ahead than this.
const maxIgnoreDays = 92

func scanIgnoreProblems(ignore, release []byte, now time.Time) []string {
	var problems []string

	var workflow struct {
		Env  map[string]string `json:"env"`
		Jobs map[string]struct {
			Env   map[string]string `json:"env"`
			Steps []struct {
				Run  string            `json:"run"`
				Uses string            `json:"uses"`
				Env  map[string]string `json:"env"`
				With map[string]string `json:"with"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := yaml.Unmarshal(release, &workflow); err != nil {
		return []string{"release.yml: " + err.Error()}
	}
	// trivy reads its settings from the environment as well as from the step:
	// a TRIVY_* set on the workflow, on the image job, or written into the
	// job's environment by an earlier step reaches the scan too (#749).
	for where, env := range map[string]map[string]string{"release.yml's env": workflow.Env, "release.yml's image job's env": workflow.Jobs["image"].Env} {
		for key, value := range env {
			if strings.HasPrefix(strings.ToUpper(key), "TRIVY_") {
				problems = append(problems, fmt.Sprintf("%s sets %s=%s, which the image scan reads", where, key, value))
			}
		}
	}
	scans := 0
	for _, step := range workflow.Jobs["image"].Steps {
		if strings.Contains(strings.ToUpper(step.Run), "TRIVY_") {
			problems = append(problems, "a step of release.yml's image job names a TRIVY_ variable, which may reach the scan: "+
				strings.SplitN(strings.TrimSpace(step.Run), "\n", 2)[0])
		}
		if !strings.HasPrefix(step.Uses, "aquasecurity/trivy-action@") {
			continue
		}
		scans++
		for key, value := range step.With {
			if want, ok := scanSettings[key]; !ok {
				problems = append(problems, "release.yml's image scan sets "+key+", which can narrow what it fails on")
			} else if want != "" && value != want {
				problems = append(problems, fmt.Sprintf("release.yml's image scan has %s %q, not %q", key, value, want))
			}
		}
		for key, want := range scanSettings {
			if _, ok := step.With[key]; want != "" && !ok {
				problems = append(problems, "release.yml's image scan does not set "+key)
			}
		}
		for key, value := range step.Env {
			if key != "TRIVY_IMAGE_SRC" || value != "docker" {
				problems = append(problems, fmt.Sprintf("release.yml's image scan sets %s=%s in its environment", key, value))
			}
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
		} else if at, err := time.Parse("2006-01-02", d); err != nil {
			problems = append(problems, where+": expired_at is not a date: "+d)
		} else if limit := now.AddDate(0, 0, maxIgnoreDays); at.After(limit) {
			problems = append(problems, fmt.Sprintf("%s: expires on %s, more than %d days from %s",
				where, d, maxIgnoreDays, now.Format("2006-01-02")))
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
