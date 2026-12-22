package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The AWS SDK's config, credentials and sts modules move together, with a
// change of internal/ekstoken: Renovate proposes the three as one group, and
// only once a person asks for it. The other modules keep the weekly group.
func TestTheAWSCredentialModulesWaitForAPerson(t *testing.T) {
	config, err := os.ReadFile(filepath.Join("..", "..", "renovate.json"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skip("no renovate.json in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range awsModuleProblems(config, gomod) {
		t.Error(problem)
	}

	const rule = `{"groupName": "aws credential modules", "matchManagers": ["gomod"], "matchPackageNames": [` +
		`"github.com/aws/aws-sdk-go-v2/config", "github.com/aws/aws-sdk-go-v2/credentials", "github.com/aws/aws-sdk-go-v2/service/sts"], ` +
		`"dependencyDashboardApproval": true}`
	const weekly = `{"groupName": "go dependencies", "matchManagers": ["gomod"], "matchUpdateTypes": ["minor", "patch"]}`
	for _, tc := range []struct {
		name, rules string
		refused     bool
	}{
		{"as it should be", weekly + "," + rule, false},
		{"no rule", weekly, true},
		{"overruled by the weekly group", rule + "," + weekly, true},
		{"released again further down", weekly + "," + rule + `,{"matchPackageNames": ["github.com/aws/**"], "dependencyDashboardApproval": false}`, true},
		{"not held", weekly + "," + strings.Replace(rule, "true", "false", 1), true},
		{"sts left out", weekly + "," + strings.Replace(rule, `, "github.com/aws/aws-sdk-go-v2/service/sts"`, "", 1), true},
		{"patches left out", weekly + "," + strings.Replace(rule, `"matchManagers"`, `"matchUpdateTypes": ["minor"], "matchManagers"`, 1), true},
		{"every AWS module held", weekly + "," + strings.Replace(rule, `"github.com/aws/aws-sdk-go-v2/config"`, `"github.com/aws/**"`, 1), true},
		{"the weekly group's name", weekly + "," + strings.Replace(rule, "aws credential modules", "go dependencies", 1), true},
		{"disabled", weekly + "," + rule + `,{"matchPackageNames": ["/aws-sdk-go-v2/config$/"], "enabled": false}`, true},
		{"released by every name but others", weekly + "," + rule + `,{"matchPackageNames": ["!k8s.io/**"], "dependencyDashboardApproval": false}`, true},
		{"released by a glob inside a name", weekly + "," + rule + `,{"matchPackageNames": ["github.com/aws/*/config"], "dependencyDashboardApproval": false}`, true},
		{"released by an expression in any case", weekly + "," + rule + `,{"matchPackageNames": ["/AWS-SDK/i"], "dependencyDashboardApproval": false}`, true},
		{"released by the name in capitals", weekly + "," + rule + `,{"matchPackageNames": ["GitHub.com/AWS/**"], "dependencyDashboardApproval": false}`, true},
		{"an unknown pattern after one that matches", weekly + "," + rule + `,{"matchPackageNames": ["k8s.io/client-go", "!k8s.io/**"]}`, true},
		{"an unknown pattern in a rule for another manager", weekly + "," + rule + `,{"matchManagers": ["npm"], "matchPackageNames": ["{a,b}"]}`, true},
		{"an expression that does not compile", weekly + "," + rule + `,{"matchPackageNames": ["/(/"]}`, true},
		{"a rule that excludes", weekly + "," + rule + `,{"excludePackageNames": ["k8s.io/client-go"], "enabled": false}`, true},
		{"a matcher this test does not know", weekly + "," + rule + `,{"matchCurrentVersion": "1.0.0", "enabled": false}`, true},
	} {
		got := awsModuleProblems([]byte(`{"packageRules": [`+tc.rules+`]}`), gomod)
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
}

// awsModuleProblems is what is wrong with renovate.json (config) for go.mod's
// modules (gomod): its package rules are applied in their order, as Renovate
// applies them, to each kind of update.
func awsModuleProblems(config, gomod []byte) []string {
	var doc struct {
		PackageRules []map[string]any `json:"packageRules"`
	}
	if err := json.Unmarshal(config, &doc); err != nil {
		return []string{"renovate.json: " + err.Error()}
	}
	var problems []string
	groups := map[string]bool{}
	for module, held := range map[string]bool{
		"github.com/aws/aws-sdk-go-v2/config":      true,
		"github.com/aws/aws-sdk-go-v2/credentials": true,
		"github.com/aws/aws-sdk-go-v2/service/sts": true,
		"github.com/aws/smithy-go":                 false,
		"k8s.io/client-go":                         false,
	} {
		if !regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(module) + ` v`).Match(gomod) {
			problems = append(problems, fmt.Sprintf("go.mod has no %s, which this test asks about", module))
		}
		for _, update := range []string{"patch", "minor", "major"} {
			got, err := renovated(doc.PackageRules, map[string]string{"matchManagers": "gomod", "matchDatasources": "go",
				"matchPackageNames": module, "matchDepNames": module, "matchDepTypes": "require", "matchFileNames": "go.mod",
				"matchUpdateTypes": update})
			if err != nil {
				return append(problems, err.Error())
			}
			switch {
			case held:
				groups[fmt.Sprint(got["groupName"])] = true
				if got["dependencyDashboardApproval"] != true || got["enabled"] == false {
					problems = append(problems, fmt.Sprintf("a %s of %s does not wait for a person's approval", update, module))
				}
			case update != "major" && (got["groupName"] != "go dependencies" || got["dependencyDashboardApproval"] == true):
				problems = append(problems, fmt.Sprintf("a %s of %s is no longer in the weekly group", update, module))
			}
		}
	}
	if len(groups) != 1 || groups["go dependencies"] || groups["<nil>"] {
		problems = append(problems, fmt.Sprintf("config, credentials and sts are not one group of their own: %v", groups))
	}
	return problems
}

// renovated is what rules leave set for one update: each rule whose every
// matcher holds, in order, a later one over an earlier. A matcher or a pattern
// it does not know is an error, in a rule that applies or not, so that a rule
// is never read as one it is not.
func renovated(rules []map[string]any, update map[string]string) (map[string]any, error) {
	out := map[string]any{}
	for _, rule := range rules {
		applies := true
		for key, value := range rule {
			if !strings.HasPrefix(key, "match") && !strings.HasPrefix(key, "exclude") {
				continue
			}
			of, known := update[key]
			patterns, list := value.([]any)
			if !known || !list {
				return nil, fmt.Errorf("a package rule matches by %s: %v, which this test does not read", key, value)
			}
			one := false
			for _, p := range patterns {
				matches, err := renovateMatches(fmt.Sprint(p), of)
				if err != nil {
					return nil, fmt.Errorf("a package rule's %s: %w", key, err)
				}
				one = one || matches
			}
			applies = applies && one
		}
		if !applies {
			continue
		}
		for key, value := range rule {
			if !strings.HasPrefix(key, "match") {
				out[key] = value
			}
		}
	}
	return out, nil
}

// renovateMatches is whether name matches one pattern of a rule: `/a regular
// expression/`, `*`, a glob ending in `/**`, or the name itself, the last two
// in any case, as Renovate reads them. Any other form is an error.
func renovateMatches(pattern, name string) (bool, error) {
	if len(pattern) > 1 && strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/") {
		re, err := regexp.Compile(pattern[1 : len(pattern)-1])
		return err == nil && re.MatchString(name), err
	}
	if pattern == "*" {
		return true, nil
	}
	literal, glob := strings.CutSuffix(pattern, "/**")
	if literal == "" || strings.HasPrefix(literal, "/") || strings.ContainsAny(literal, "!*?[]{}()|\\") {
		return false, fmt.Errorf("the pattern %q is of a form this test does not read", pattern)
	}
	literal, name = strings.ToLower(literal), strings.ToLower(name)
	if glob {
		return strings.HasPrefix(name, literal+"/"), nil
	}
	return literal == name, nil
}
