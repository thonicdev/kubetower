package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// helm and kubectl reach the image from their upstream releases, each
// download refused unless its SHA-256 is the pinned one, and never from an
// Alpine package (#719). An Alpine package lagged behind upstream's security
// releases, and trivy attributes a file a package installed to that package,
// so it never read the binaries' own Go modules.
//
// The Dockerfile is in the image's build context, so this runs in the image's
// test gate too; it skips where the file is absent, a tree it cannot judge.
func TestTheImageTakesHelmAndKubectlFromUpstream(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "Dockerfile"))
	if os.IsNotExist(err) {
		t.Skip("no Dockerfile at the repository root in this tree")
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range upstreamToolProblems(string(raw)) {
		t.Error(problem)
	}

	sum := strings.Repeat("a", 64)
	good := `FROM alpine:3.25 AS tools
ARG HELM_VERSION=3.22.2
ARG HELM_SHA256_AMD64=` + sum + `
ARG HELM_SHA256_ARM64=` + sum + `
ARG KUBECTL_VERSION=1.37.4
ARG KUBECTL_SHA256_AMD64=` + sum + `
ARG KUBECTL_SHA256_ARM64=` + sum + `
RUN set -eux; \
    get /tmp/helm.tar.gz "https://get.helm.sh/helm-v${HELM_VERSION}-linux-${arch}.tar.gz"; \
    echo "${helm_sum}  /tmp/helm.tar.gz" | sha256sum -c -; \
    # a comment inside the RUN
    get /out/kubectl "https://dl.k8s.io/release/v${KUBECTL_VERSION}/bin/linux/${arch}/kubectl"; \
    echo "${kubectl_sum}  /out/kubectl" | sha256sum -c -

FROM alpine:3.25 AS runtime
RUN apk upgrade --no-cache \
    && apk add --no-cache \
        aws-cli \
        bash
COPY --from=tools /out/helm /out/kubectl /usr/local/bin/
`
	for _, tc := range []struct {
		name    string
		file    string
		refused bool
	}{
		{"the Dockerfile as it should be", good, false},
		{"helm from apk", strings.Replace(good, "        aws-cli \\\n", "        aws-cli \\\n        helm \\\n", 1), true},
		{"kubectl from apk, pinned", strings.Replace(good, "        bash\n", "        bash kubectl=1.37.4-r0\n", 1), true},
		{"helm from apk in another RUN", strings.Replace(good, "COPY --from", "RUN apk add helm\nCOPY --from", 1), true},
		{"helm unchecked", strings.Replace(good, `echo "${helm_sum}  /tmp/helm.tar.gz" | sha256sum -c -; \`, `true; \`, 1), true},
		{"kubectl unchecked", strings.Replace(good, `echo "${kubectl_sum}  /out/kubectl" | sha256sum -c -`, `true`, 1), true},
		{"helm checked before its download", strings.Replace(strings.Replace(good,
			`    echo "${helm_sum}  /tmp/helm.tar.gz" | sha256sum -c -; \`+"\n", "", 1),
			`RUN set -eux; \`, `RUN set -eux; \`+"\n"+`    echo "${helm_sum}  /tmp/helm.tar.gz" | sha256sum -c -; \`, 1), true},
		{"another file checked", strings.Replace(good, `"${kubectl_sum}  /out/kubectl"`, `"${kubectl_sum}  /tmp/other"`, 1), true},
		{"helm from another host", strings.Replace(good, "https://get.helm.sh/", "https://mirror.example/", 1), true},
		{"a checksum missing", strings.Replace(good, "ARG KUBECTL_SHA256_ARM64="+sum+"\n", "", 1), true},
		{"a checksum that is not one", strings.Replace(good, "ARG HELM_SHA256_AMD64="+sum, "ARG HELM_SHA256_AMD64=", 1), true},
		{"not copied into the runtime", strings.Replace(good, "COPY --from=tools /out/helm /out/kubectl /usr/local/bin/\n", "", 1), true},
	} {
		if refused := len(upstreamToolProblems(tc.file)) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, upstreamToolProblems(tc.file))
		}
	}
}

// upstreamTool is one of the two command-line tools the image takes from its
// upstream release rather than from Alpine.
type upstreamTool struct {
	name, arg, url string
}

var upstreamTools = []upstreamTool{
	{"helm", "HELM", "https://get.helm.sh/"},
	{"kubectl", "KUBECTL", "https://dl.k8s.io/release/"},
}

var (
	// apkAdd is one `apk add` and its arguments, up to the end of the command.
	apkAdd = regexp.MustCompile(`apk\s+add\b([^;&|]*)`)
	// download is `get <file> "<url>..."`, the tools stage's download helper.
	download = regexp.MustCompile(`get\s+(\S+)\s+"([^"]+)"`)
)

// dockerInstructions are the Dockerfile's instructions, each on one line: a
// continued line joined to the next, comment lines dropped.
func dockerInstructions(file string) []string {
	var out []string
	current := ""
	for _, line := range strings.Split(file, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasSuffix(trimmed, `\`) {
			current += strings.TrimSuffix(trimmed, `\`) + " "
			continue
		}
		current += trimmed
		if strings.TrimSpace(current) != "" {
			out = append(out, current)
		}
		current = ""
	}
	return out
}

func upstreamToolProblems(file string) []string {
	var problems []string
	instructions := dockerInstructions(file)
	for _, inst := range instructions {
		if !strings.HasPrefix(inst, "RUN ") {
			continue
		}
		for _, add := range apkAdd.FindAllStringSubmatch(inst, -1) {
			for _, word := range strings.Fields(add[1]) {
				name, _, _ := strings.Cut(strings.SplitN(word, "~", 2)[0], "=")
				for _, tool := range upstreamTools {
					if name == tool.name {
						problems = append(problems, tool.name+" is installed with apk add, not from its upstream release")
					}
				}
			}
		}
	}
	for _, tool := range upstreamTools {
		for _, arch := range []string{"AMD64", "ARM64"} {
			arg := regexp.MustCompile(`(?m)^ARG ` + tool.arg + `_SHA256_` + arch + `=[0-9a-f]{64}\s*$`)
			if !arg.MatchString(file) {
				problems = append(problems, "no ARG "+tool.arg+"_SHA256_"+arch+" holding a SHA-256")
			}
		}
		checked := false
		for _, inst := range instructions {
			if !strings.HasPrefix(inst, "RUN ") {
				continue
			}
			for _, m := range download.FindAllStringSubmatchIndex(inst, -1) {
				target, url := inst[m[2]:m[3]], inst[m[4]:m[5]]
				if !strings.HasPrefix(url, tool.url) {
					continue
				}
				check := regexp.MustCompile(`echo "\$\{` + tool.name + `_sum\}  ` + regexp.QuoteMeta(target) + `" \| sha256sum -c -`)
				if loc := check.FindStringIndex(inst); loc != nil && loc[0] > m[1] {
					checked = true
				}
			}
		}
		if !checked {
			problems = append(problems, tool.name+" is not downloaded from "+tool.url+" and checked against its pinned SHA-256")
		}
		copied := false
		for _, inst := range instructions {
			if strings.HasPrefix(inst, "COPY --from=tools ") && strings.Contains(inst, "/out/"+tool.name+" ") &&
				strings.HasSuffix(inst, " /usr/local/bin/") {
				copied = true
			}
		}
		if !copied {
			problems = append(problems, tool.name+" is not copied from the tools stage into /usr/local/bin")
		}
	}
	return problems
}
