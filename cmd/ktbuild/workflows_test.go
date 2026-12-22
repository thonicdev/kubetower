package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

// TestTheReleaseGateNamesJobsCIStillHas. release.yml's `verify` job decides
// that a commit passed ci by finding two jobs of a ci.yml run by their display
// names: the Go job and the front-end job. Renaming either in ci.yml would make
// every tag refuse - the safe direction, but a surprise on the day of a
// release - so a rename has to fail here, on the pull request that makes it.
//
// Skipped only where .github is absent: the image's build context drops it
// (`.dockerignore`), and this suite runs inside that build.
func TestTheReleaseGateNamesJobsCIStillHas(t *testing.T) {
	workflows := filepath.Join("..", "..", ".github", "workflows")
	ci, err := os.ReadFile(filepath.Join(workflows, "ci.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("ci.yml is not in this tree (the image's build context excludes .github), so the "+
			"release gate's job names are UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	release, err := os.ReadFile(filepath.Join(workflows, "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"gofmt, vet, test -race, the contract from outside", "front end - lint, typecheck, build"}
	for _, name := range names {
		if !strings.Contains(string(ci), "    name: "+name+"\n") {
			t.Errorf("ci.yml has no job named %q, and release.yml's verify job looks for it: "+
				"every tag would be refused as not having passed ci", name)
		}
		if !strings.Contains(string(release), `.name == "`+name+`"`) {
			t.Errorf("release.yml's verify job no longer looks for the ci job %q; if the gate "+
				"changed, change this test with it", name)
		}
	}
	// And it counts all of them: a list that grew while the count did not
	// would accept a run missing one.
	if want := fmt.Sprintf(`if [ "$n" = %d ]`, len(names)); !strings.Contains(string(release), want) {
		t.Errorf("release.yml's verify job does not require all %d jobs (%s)", len(names), want)
	}
}

// workflowJobs parses a workflow and returns its jobs, or skips where .github
// is absent (the image's build context).
func workflowJobs(t *testing.T, file string) map[string]map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", file))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", file, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return doc.Jobs
}

// jobText is everything a job runs or is handed, as one string: the run:
// scripts and the env: values of its steps, in order.
func jobText(job map[string]any) string {
	var b strings.Builder
	steps, _ := job["steps"].([]any)
	for _, step := range steps {
		m, _ := step.(map[string]any)
		if env, ok := m["env"].(map[string]any); ok {
			keys := make([]string, 0, len(env))
			for k := range env {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				fmt.Fprintf(&b, "%s: %v\n", k, env[k])
			}
		}
		if run, ok := m["run"].(string); ok {
			b.WriteString(run + "\n")
		}
	}
	return b.String()
}

func needs(job map[string]any) []string {
	var out []string
	switch v := job["needs"].(type) {
	case string:
		out = append(out, v)
	case []any:
		for _, n := range v {
			out = append(out, fmt.Sprint(n))
		}
	}
	return out
}

// TestTheReleaseChecksTheSetupItShips. release.yml's setup job runs only from a
// tag, so reading it is the only guard on three things:
//
//   - the setup job checks the zip it wraps against the archives job's own
//     checksum output before building on it, and wraps it with -stage;
//   - the draft checks the setup it downloads against the setup job's hash
//     output, not against a file that traveled with it;
//   - the image is pushed only after the setup exists, since a push is the one
//     step a re-run cannot take back.
func TestTheReleaseChecksTheSetupItShips(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	setup, ok := jobs["setup"]
	if !ok {
		t.Fatal("release.yml has no setup job")
	}
	if outputs, _ := setup["outputs"].(map[string]any); outputs["sha256"] == nil {
		t.Error("the setup job has no sha256 output for the draft to check against")
	}
	text := jobText(setup)
	sums := strings.Index(text, `echo "$SUMS  checksums.txt" | sha256sum --check --strict`)
	zip := strings.Index(text, `grep -F "  ./$zip" checksums.txt | sha256sum --check --strict`)
	build := strings.Index(text, "go run ./cmd/ktbuild -os windows -arch amd64 -setup -stage ")
	switch {
	case sums < 0:
		t.Error("the setup job does not check checksums.txt against the archives job's output")
	case zip < 0:
		t.Error("the setup job does not check the Windows zip against checksums.txt")
	case build < 0:
		t.Error("the setup job does not build with -stage, around the zip's binary")
	case !(sums < zip && zip < build):
		t.Error("the setup job builds before it has checked what it builds on")
	}
	if !strings.Contains(text, "SUMS: ${{ needs.archives.outputs.sums }}") {
		t.Error("the setup job's SUMS is not the archives job's output")
	}

	draft := jobs["draft"]
	dtext := jobText(draft)
	for _, want := range []string{
		"SETUP: ${{ needs.setup.outputs.sha256 }}",
		`echo "$SETUP  ./kubetower-${VERSION}-setup.exe" | sha256sum --check --strict`,
		`echo "$SETUP  ./kubetower-${VERSION}-setup.exe" >> checksums.txt`,
		"for v in SUMS SETUP ",
	} {
		if !strings.Contains(dtext, want) {
			t.Errorf("the draft job does not carry %q, so the setup it publishes is unchecked", want)
		}
	}
	for _, job := range []string{"image", "draft"} {
		if !slices.Contains(needs(jobs[job]), "setup") {
			t.Errorf("release.yml's %s job does not need setup: %v", job, needs(jobs[job]))
		}
	}
}

// TestTheReleaseWriteScopesAreHeldAndDropped. release.yml's image and draft
// jobs hold its only write scopes (image's identity token and attestation
// included, to sign and attest what it pushed), and run on a GitHub-hosted runner
// (TestEveryJobRunsOnThePool pins where). Should one ever run on a runner that
// is not discarded, what is pinned here is what keeps a credential from outliving
// the job: the workflow grants nothing, each holds exactly its
// one write permission, the registry login goes into a directory of the job's
// own and never ~/.docker, gh keeps its directory under runner.temp, and an
// always() step logs out and removes it all as the job's last step.
func TestTheReleaseWriteScopesAreHeldAndDropped(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("release.yml is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Permissions any `json:"permissions"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if got, ok := doc.Permissions.(map[string]any); !ok || len(got) != 0 {
		t.Errorf("release.yml's workflow-level permissions are %v, not {}", doc.Permissions)
	}
	jobs := workflowJobs(t, "release.yml")
	for name, job := range jobs {
		perms, _ := job["permissions"].(map[string]any)
		for scope, level := range perms {
			if level != "write" {
				continue
			}
			// image-sign signs and attests what image pushed (#715, #739):
			// cosign's keyless identity and the attestation are its writes,
			// and the registry, where both are pushed. image holds only the
			// registry, so none of its steps can sign as this release.
			allowed := map[string][]string{"image": {"packages"}, "image-sign": {"packages", "id-token", "attestations"},
				"draft": {"contents"}}[name]
			if !slices.Contains(allowed, scope) {
				t.Errorf("release.yml's %s job holds %s: write; only image may write packages, image-sign packages, "+
					"id-token and attestations, and draft contents", name, scope)
			}
		}
	}
	for name, want := range map[string]string{"image": "packages", "image-sign": "id-token", "draft": "contents"} {
		job, ok := jobs[name]
		if !ok {
			t.Errorf("release.yml has no %s job", name)
			continue
		}
		perms, _ := job["permissions"].(map[string]any)
		if perms[want] != "write" {
			t.Errorf("release.yml's %s job does not hold %s: write (%v)", name, want, perms)
		}
		all := steps(job)
		if len(all) == 0 {
			t.Errorf("release.yml's %s job has no steps", name)
			continue
		}
		last := all[len(all)-1]
		run, _ := last["run"].(string)
		if fmt.Sprint(last["if"]) != "always()" {
			t.Errorf("release.yml's %s job does not end on an always() clean-up step (its last step runs if %v)", name, last["if"])
		}
		cleanup := []string{`rm -rf "$GH_CONFIG_DIR"`}
		if name == "image-sign" {
			cleanup = []string{`rm -rf "$KT_ATTEST_HOME"`, `docker --config "$KT_DOCKER_CONFIG" logout ghcr.io`, `rm -rf "$KT_DOCKER_CONFIG"`}
		} else if name == "image" {
			cleanup = append(cleanup, `docker --config "$KT_DOCKER_CONFIG" logout ghcr.io`, `rm -rf "$KT_DOCKER_CONFIG"`,
				`docker image rm "$REF"`,
				// A daemon that does not answer is a failure, never "the image is gone".
				`if ! docker info >/dev/null 2>&1; then`, `grep -qi 'no such image'`)
		} else {
			cleanup = []string{`for d in dist "$GH_CONFIG_DIR"; do`, `rm -rf "$d"`}
		}
		for _, want := range cleanup {
			if !strings.Contains(run, want) {
				t.Errorf("release.yml's %s job's last always() step does not run %q", name, want)
			}
		}
		// A clean-up that fails is a red job, never a green one with a line in
		// the log: every FAIL sets rc, and the step ends on it.
		lines := strings.Split(strings.TrimSpace(run), "\n")
		if got := strings.TrimSpace(lines[len(lines)-1]); got != "exit $rc" {
			t.Errorf("release.yml's %s job's clean-up ends on %q, not `exit $rc`, so a failed clean-up would read green", name, got)
		}
		for _, line := range lines {
			if strings.Contains(line, `echo "FAIL`) && !strings.Contains(line, "rc=1") {
				t.Errorf("release.yml's %s job's clean-up reports a failure without failing: %s", name, strings.TrimSpace(line))
			}
		}
		if n := strings.Count(run, "rc=1"); n == 0 {
			t.Errorf("release.yml's %s job's clean-up never sets rc=1, so it cannot fail", name)
		}
		// rc starts at 0 once, at the top, and is only ever raised after: an
		// `rc=0` further down, or any `exit` before the last line, would turn a
		// failed clean-up green.
		if !strings.HasPrefix(strings.TrimSpace(run), "set +e") {
			t.Errorf("release.yml's %s job's clean-up does not start with `set +e`: under the step's `bash -e` "+
				"one failing action would stop the ones after it", name)
		}
		if got := regexp.MustCompile(`\brc=[^1]`).FindAllString(run, -1); len(got) != 1 || !strings.Contains(run, "\nrc=0\n") {
			t.Errorf("release.yml's %s job's clean-up sets rc other than to 1 %d times (%q), want `rc=0` once, at the top",
				name, len(got), got)
		} else if first := strings.Index(run, "\nrc=0\n"); first > strings.Index(run, "rc=1") {
			t.Errorf("release.yml's %s job's clean-up sets rc=0 after it has raised it", name)
		}
		if n := len(regexp.MustCompile(`(?m)(^|[;&|]\s*|\s)exit\b`).FindAllString(run, -1)); n != 1 {
			t.Errorf("release.yml's %s job's clean-up has %d exits, want only the last `exit $rc`", name, n)
		}
		if last["continue-on-error"] != nil {
			t.Errorf("release.yml's %s job's clean-up has continue-on-error, so a failure would not turn the job red", name)
		}
		// Every step that calls gh keeps its directory under runner.temp.
		for _, step := range all {
			env, _ := step["env"].(map[string]any)
			if env["GH_TOKEN"] != nil && !strings.HasPrefix(fmt.Sprint(env["GH_CONFIG_DIR"]), "${{ runner.temp }}/") {
				t.Errorf("release.yml's %s job's step %q hands gh a token with GH_CONFIG_DIR %v, not under runner.temp",
					name, step["name"], env["GH_CONFIG_DIR"])
			}
		}
	}
	// draft has no checkout and the pool keeps the workspace, so it empties
	// dist before the first download: a dist left by a killed run would fail
	// every re-run.
	draft := jobs["draft"]
	empty := stepWhere(draft, runs("rm -rf dist\nmkdir dist\n"))
	download := stepWhere(draft, func(s map[string]any) bool {
		uses, _ := s["uses"].(string)
		return strings.HasPrefix(uses, "actions/download-artifact@")
	})
	switch {
	case empty < 0:
		t.Error("release.yml's draft job does not start from an empty dist (`rm -rf dist` then `mkdir dist`)")
	case download < 0:
		t.Error("release.yml's draft job downloads nothing, which this compares against")
	case empty > download:
		t.Error("release.yml's draft job empties dist after it has downloaded into it")
	}

	// The login: into a directory of the job's own, never the runner user's
	// ~/.docker, and every later docker call that talks to the registry with it.
	for _, name := range []string{"image", "image-sign"} {
		login := jobText(jobs[name])
		wants := []string{
			`cfg=$(mktemp -d "$RUNNER_TEMP/docker-config.XXXXXX")`,
			`docker --config "$cfg" login ghcr.io`,
		}
		if name == "image" {
			wants = append(wants, `docker --config "$cfg" push "$REF"`)
		}
		for _, want := range wants {
			if !strings.Contains(login, want) {
				t.Errorf("release.yml's %s job does not carry %q", name, want)
			}
		}
		if regexp.MustCompile(`docker (login|push)`).MatchString(login) {
			t.Errorf("release.yml's %s job logs in or pushes without --config, into the runner user's ~/.docker", name)
		}
	}
	if regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*docker/login-action`).Match(raw) {
		t.Error("release.yml uses docker/login-action, which writes the credential into ~/.docker")
	}
}

// TestTheHeavyJobsAreFullTierOnly. A pull request and a push to main run the fast tier
// only. The cross-compile, the Windows setup, the macOS disk images and the
// docker build run on the full tier - the weekly schedule on main, or a
// dispatch asking for it - and on a tag in release.yml; the docker build also
// runs on a pull request that touches what only the image build reads. detect
// decides both, and the jobs read its answer and nothing else.
func TestTheHeavyJobsAreFullTierOnly(t *testing.T) {
	jobs := workflowJobs(t, "ci.yml")
	for job, want := range map[string]string{
		// `!cancelled()` because they also need `web`, whose lint failing is no
		// reason to skip them (TestEveryBinaryThatShipsEmbedsTheConsole).
		"platforms":      "${{ !cancelled() && needs.go.result == 'success' && needs.detect.outputs.go == 'yes' && needs.detect.outputs.full == 'yes' }}",
		"setup":          "${{ !cancelled() && needs.detect.outputs.go == 'yes' && needs.detect.outputs.full == 'yes' }}",
		"dmg":            "needs.detect.outputs.go == 'yes' && needs.detect.outputs.full == 'yes'",
		"windows-update": "${{ !cancelled() && needs.setup.result == 'success' && needs.detect.outputs.full == 'yes' }}",
		"go-windows":     "${{ !cancelled() && needs.go.result == 'success' && needs.detect.outputs.go == 'yes' && needs.detect.outputs.full == 'yes' }}",
		"image":          "needs.detect.outputs.image == 'yes'",
	} {
		j, ok := jobs[job]
		if !ok {
			t.Errorf("ci.yml has no %s job", job)
			continue
		}
		if got := fmt.Sprint(j["if"]); got != want {
			t.Errorf("ci.yml's %s job runs if %q, not %q", job, got, want)
		}
	}
	detect := jobs["detect"]
	env, _ := detect["env"].(map[string]any)
	// The full tier is the schedule and a dispatch asking for it: never a push
	// or a pull request.
	full := fmt.Sprint(env["FULL"])
	if want := "${{ github.event_name == 'schedule' || (github.event_name == 'workflow_dispatch' && inputs.full == true) }}"; full != want {
		t.Errorf("ci.yml's full tier is %q, not the schedule or a dispatch asking for it (%q)", full, want)
	}
	text := jobText(detect)
	for _, want := range []string{
		`full=no; [ "$FULL" = "true" ] && full=yes`,
		`if [ $full = yes ]; then`,
		`elif [ "$EVENT" = pull_request ]; then`,
		`grep -qE "$IMAGE_INPUTS"`,
		`echo "image=$image"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("ci.yml's detect job does not carry %q", want)
		}
	}

	// What only the image build reads sends a pull request to the docker
	// build; a source file, proved by the go and web jobs, does not.
	inputs, err := regexp.Compile(fmt.Sprint(env["IMAGE_INPUTS"]))
	if err != nil {
		t.Fatalf("ci.yml's IMAGE_INPUTS is not a regular expression: %v", err)
	}
	for path, want := range map[string]bool{
		"Dockerfile":                       true,
		"build/Dockerfile.dev":             true,
		".dockerignore":                    true,
		"go.mod":                           true,
		"go.sum":                           true,
		"web/package.json":                 true,
		"web/ui/package.json":              true,
		"web/pnpm-lock.yaml":               true,
		"web/pnpm-workspace.yaml":          true,
		"web/index.html":                   true,
		"web/vite.config.ts":               true,
		"api/openapi.yaml":                 true,
		"internal/web/static/pwa/icon.svg": true,
		"internal/web/static/pwa/icon-maskable.svg":    true,
		"internal/web/static/pwa/manifest.webmanifest": true,
		"cmd/ktnotices/main.go":                        true,
		"LICENSE":                                      true,
		"LICENSING.md":                                 true,
		"internal/resources/resources.go":              false,
		"web/ui/src/App.tsx":                           false,
		"boundary/go.mod":                              false,
		"mygo.mod":                                     false,
		"cmd/ktbuild/main.go":                          false,
	} {
		if got := inputs.MatchString(path); got != want {
			t.Errorf("ci.yml's IMAGE_INPUTS matches %s: %v, want %v", path, got, want)
		}
	}
	// And every file the Dockerfile copies or adds by name from the context
	// is one (dockerfileSources says how a line is read).
	if dockerfile, err := os.ReadFile(filepath.Join("..", "..", "Dockerfile")); err == nil {
		named := dockerfileSources(string(dockerfile))
		if len(named) == 0 {
			t.Error("no COPY or ADD of a named file found in the Dockerfile, so this checked nothing")
		}
		for _, src := range named {
			if !inputs.MatchString(src) {
				t.Errorf("the Dockerfile copies %s, which IMAGE_INPUTS does not name", src)
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// `on:` is read the YAML 1.1 way by sigs.k8s.io/yaml, as the key `true`,
	// so both spellings are looked up: a test that only read "on" would find
	// no trigger at all and pass anything.
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	on, _ := doc["on"].(map[string]any)
	if on == nil {
		on, _ = doc["true"].(map[string]any)
	}
	if on["pull_request"] == nil || on["push"] == nil {
		t.Fatalf("ci.yml's triggers could not be read (%v), so its schedule is unchecked", on)
	}
	// One schedule, weekly: Sunday 02:00 UTC, outside working hours in Paris.
	schedule, _ := on["schedule"].([]any)
	if len(schedule) != 1 {
		t.Fatalf("ci.yml has %d schedules, want the one weekly full tier", len(schedule))
	}
	if cron := fmt.Sprint(schedule[0].(map[string]any)["cron"]); cron != "0 2 * * 0" {
		t.Errorf("ci.yml's schedule is %q, not the weekly full tier %q", cron, "0 2 * * 0")
	}
}

// dockerfileSources is every file a Dockerfile's COPY and ADD instructions take
// from the build context by name: continuation lines joined, any flag
// (`--chown=`, `--chmod=`, `--link`) skipped, a `--from=` copy - from a stage
// or an image, not the context - left out, the destination dropped, and a
// directory or `.` left out, since its files are sources the go and web jobs
// prove. A JSON-array form is read too.
func dockerfileSources(dockerfile string) []string {
	joined := strings.ReplaceAll(dockerfile, "\\\n", " ")
	var out []string
	for _, line := range strings.Split(joined, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		switch strings.ToUpper(fields[0]) {
		case "COPY", "ADD":
		default:
			continue
		}
		args := fields[1:]
		fromStage := false
		for len(args) > 0 && strings.HasPrefix(args[0], "--") {
			if strings.HasPrefix(args[0], "--from=") {
				fromStage = true
			}
			args = args[1:]
		}
		if fromStage || len(args) < 2 {
			continue
		}
		if strings.HasPrefix(args[0], "[") {
			var list []string
			if json.Unmarshal([]byte(strings.Join(args, " ")), &list) != nil || len(list) < 2 {
				continue
			}
			args = list
		}
		for _, src := range args[:len(args)-1] {
			if strings.HasSuffix(src, "/") || src == "." || strings.Contains(src, "://") {
				continue
			}
			out = append(out, src)
		}
	}
	return out
}

// TestDockerfileSourcesReadsEveryForm holds dockerfileSources to the shapes a
// Dockerfile can take, so the IMAGE_INPUTS check cannot go blind on one.
func TestDockerfileSourcesReadsEveryForm(t *testing.T) {
	got := dockerfileSources(strings.Join([]string{
		"FROM alpine AS a",
		"COPY go.mod go.sum ./",
		"COPY --chown=1000:1000 LICENSE /x/",
		"COPY --chmod=644 --link web/index.html /x/",
		"ADD api/openapi.yaml /api/",
		"add --chown=0:0 cmd/ktnotices/main.go /x/",
		`COPY ["internal/web/static/pwa/icon.svg", "/icons/"]`,
		"COPY internal/web/static/pwa/icon.svg \\",
		"     internal/web/static/pwa/icon-maskable.svg ./",
		"COPY --from=console /web/dist ./web/dist",
		"COPY --from=build /src/LICENSE /usr/share/",
		"COPY web/ ./",
		"COPY . .",
		"ADD https://example.invalid/x.tgz /x/",
	}, "\n"))
	want := []string{"go.mod", "go.sum", "LICENSE", "web/index.html", "api/openapi.yaml", "cmd/ktnotices/main.go",
		"internal/web/static/pwa/icon.svg", "internal/web/static/pwa/icon.svg", "internal/web/static/pwa/icon-maskable.svg"}
	if !slices.Equal(got, want) {
		t.Errorf("dockerfileSources read %q, want %q", got, want)
	}
}

// TestSmokeWatchesWhatTheConsoleImports. smoke.yml's header says how its paths
// are derived: every package of this module that the smoke's binaries link,
// dependencies of dependencies included (`go list -deps`). This asks Go for
// that list and holds the paths to it, so a new import anywhere in the graph
// does not leave smoke blind to the package it brings in. Skipped where .github
// is absent.
func TestSmokeWatchesWhatTheConsoleImports(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "smoke.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("smoke.yml is not in this tree (the image's build context excludes .github): %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	on, _ := doc["on"].(map[string]any)
	if on == nil {
		on, _ = doc["true"].(map[string]any)
	}
	pr, _ := on["pull_request"].(map[string]any)
	listed, _ := pr["paths"].([]any)
	if len(listed) == 0 {
		t.Fatalf("smoke.yml's pull_request paths could not be read (%v)", on)
	}
	paths := map[string]bool{}
	for _, p := range listed {
		paths[fmt.Sprint(p)] = true
	}
	const module = "github.com/thonicdev/kubetower/"
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if not .Standard}}{{.ImportPath}}{{end}}",
		"./internal/web", "./internal/api", "./app",
		"./cmd/kubetower", "./cmd/ktbuild", "./cmd/ktnotices", "./cmd/devpassword")
	cmd.Dir = filepath.Join("..", "..")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	seen := 0
	for _, imp := range strings.Fields(string(out)) {
		if !strings.HasPrefix(imp, module) {
			continue
		}
		seen++
		// Covered by its own directory or one above it.
		covered := false
		for dir := strings.TrimPrefix(imp, module); dir != "." && dir != ""; dir = filepath.ToSlash(filepath.Dir(dir)) {
			if paths[dir+"/**"] {
				covered = true
				break
			}
		}
		if !covered {
			t.Errorf("the smoke's binaries link %s, and no path of smoke.yml's covers it", imp)
		}
	}
	if seen == 0 {
		t.Fatal("go list named no package of this module, so this checked nothing")
	}
	for _, want := range []string{"web/**", "api/openapi.yaml", "app/**", "internal/web/**", "internal/terminal/**",
		"extras/kubeadjust/**", "cmd/kubetower/**", "go.mod", "go.sum"} {
		if !paths[want] {
			t.Errorf("smoke.yml's paths do not name %s", want)
		}
	}
}

// TestNoRunOnMainIsCancelled. Every workflow that runs on a pull request or a
// push cancels a superseded pull-request run and nothing else, and groups
// every other event by commit, so a merge to main is never canceled - not
// even while pending, which one group per ref would do to the middle one of
// three quick merges.
func TestNoRunOnMainIsCancelled(t *testing.T) {
	const (
		group  = "${{ github.workflow }}-${{ github.event_name == 'pull_request' && github.ref || github.sha }}"
		cancel = "${{ github.event_name == 'pull_request' }}"
	)
	for _, file := range []string{"ci.yml", "guards.yml", "layout.yml", "security.yml", "smoke.yml"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", file))
		if errors.Is(err, fs.ErrNotExist) {
			t.Skipf("%s is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", file, err)
		}
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Concurrency map[string]any `json:"concurrency"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if got := fmt.Sprint(doc.Concurrency["group"]); got != group {
			t.Errorf("%s's concurrency group is %q, not %q", file, got, group)
		}
		if got := fmt.Sprint(doc.Concurrency["cancel-in-progress"]); got != cancel {
			t.Errorf("%s cancels in progress on %q, not %q", file, got, cancel)
		}
	}
}

// TestNoJobHoldsAConcurrencyGroup. A group keeps one run in progress and one
// pending, and a newer pending run cancels the older: a job-level group shared
// across pull requests, such as the smoke's `smoke-on-the-pool` was, cancels
// one pull request's run for another's, and it has to be rerun by hand, where
// the same can happen again (#691). The workflow-level group of ci, guards,
// layout, security and smoke (TestNoRunOnMainIsCancelled) already cancels a
// run superseded by a newer push to the same pull request, and that is the
// only cancellation wanted; release.yml's and tools-image.yml's cancel
// nothing. A limit on where a job runs is carried by its runner's labels,
// where a second job waits in GitHub's queue (smokeRunsOn).
func TestNoJobHoldsAConcurrencyGroup(t *testing.T) {
	files := workflowFiles(t, filepath.Join("..", "..", ".github", "workflows"))
	jobs := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		problems, n := jobConcurrencyProblems(filepath.Base(file), raw)
		jobs += n
		for _, problem := range problems {
			t.Error(problem)
		}
	}
	if jobs == 0 {
		t.Fatal("no job found in .github/workflows, so this test checked nothing")
	}

	for _, tc := range []struct {
		name, workflow string
		refused        bool
	}{
		{"the pool's group, as smoke.yml held it", "jobs:\n  smoke:\n    concurrency:\n      group: smoke-on-the-pool\n" +
			"      cancel-in-progress: false\n", true},
		{"a group as a bare string", "jobs:\n  smoke:\n    concurrency: smoke-on-the-pool\n", true},
		{"a group per ref", "jobs:\n  smoke:\n    concurrency:\n      group: ${{ github.ref }}\n", true},
		{"a group in a flow mapping", "jobs: { smoke: { concurrency: { group: pool } } }\n", true},
		{"the workflow's own group and none on the job", "concurrency:\n  group: x\njobs:\n  smoke:\n    runs-on: x\n", false},
		{"no group at all", "jobs:\n  smoke:\n    runs-on: x\n", false},
	} {
		problems, _ := jobConcurrencyProblems("test.yml", []byte(tc.workflow))
		if refused := len(problems) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, problems)
		}
	}
}

// jobConcurrencyProblems is every job of one workflow that holds a concurrency
// group, and how many jobs it read; read strictly, as runsOnProblems reads.
func jobConcurrencyProblems(name string, raw []byte) ([]string, int) {
	var workflow struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	strict, err := yaml.YAMLToJSONStrict(raw)
	if err == nil {
		err = json.Unmarshal(strict, &workflow)
	}
	if err != nil {
		return []string{fmt.Sprintf("%s cannot be read as a workflow (%v), so its jobs' concurrency is unchecked", name, err)}, 0
	}
	ids := make([]string, 0, len(workflow.Jobs))
	for id := range workflow.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var problems []string
	for _, id := range ids {
		if group, ok := workflow.Jobs[id]["concurrency"]; ok {
			problems = append(problems, fmt.Sprintf("%s job %q holds the concurrency group %v: a newer pending run "+
				"cancels the one waiting, another pull request's included. Leave cancelling to the workflow's group, "+
				"and carry a limit on where it runs in its runner's labels", name, id, group))
		}
	}
	return problems, len(ids)
}

// runsOn is the runs-on of every job here outside the release's files but
// smoke.yml's smoke job, releaseRunsOn that of every job in them, and
// smokeRunsOn the smoke job's. A job runs where a repository
// variable says - RUNS_ON, or RUNS_ON_RELEASE for the release's jobs, each a
// JSON list of runner labels such as ["self-hosted","linux"] - and on a
// GitHub-hosted runner when the variable is unset, so a copy of this
// repository that sets nothing runs on hosted runners and needs no runner of
// its own.
//
// **The fork test in the expression does not keep a fork's code off the pool.**
// A pull request from a fork runs the fork's own copy of the workflow, so the
// fork can write any runs-on it likes and this expression binds nothing for
// that run. What keeps a fork's code off a self-hosted runner - which is not
// discarded after a job, keeps what the job left on disk and shares its machine
// with the next job - lies outside this repository's files, in two settings
// this test cannot read: whether every run from an outside contributor waits
// for a member's approval, and whether the runner group admits public
// repositories. While the group refuses them, no job of this public
// repository runs on it: a variable naming its labels leaves the jobs that
// read it queued until they time out. While it admits them, the approval is
// the only guard. The fork test stays because it costs nothing: a fork that
// leaves the expression as it is runs on a hosted runner. It is not what
// guards the pool.
const (
	runsOn = "${{ github.event_name == 'pull_request' && " +
		"github.event.pull_request.head.repo.full_name != github.repository && 'ubuntu-latest' || " +
		"vars.RUNS_ON && fromJSON(vars.RUNS_ON) || 'ubuntu-latest' }}"
	releaseRunsOn = "${{ github.event_name == 'pull_request' && " +
		"github.event.pull_request.head.repo.full_name != github.repository && 'ubuntu-latest' || " +
		"vars.RUNS_ON_RELEASE && fromJSON(vars.RUNS_ON_RELEASE) || 'ubuntu-latest' }}"
	// smokeRunsOn is smoke.yml's smoke job's, and no other job's. On the pool,
	// runners share a VM two by two and two kind clusters on one VM turn the
	// browser path red, so RUNS_ON_SMOKE names labels one runner per VM
	// carries, and a second smoke run queues for that runner. Unset, the smoke
	// runs on a hosted runner even when RUNS_ON names the pool (#691). Only the
	// expression is checked here: the variable's value is outside the tree, and
	// one naming RUNS_ON's labels alone would put two clusters on one VM with
	// every test green (smoke.yml's header says how to set it).
	smokeRunsOn = "${{ github.event_name == 'pull_request' && " +
		"github.event.pull_request.head.repo.full_name != github.repository && 'ubuntu-latest' || " +
		"vars.RUNS_ON_SMOKE && fromJSON(vars.RUNS_ON_SMOKE) || 'ubuntu-latest' }}"
)

// smokeJob is the one job that reads RUNS_ON_SMOKE.
var smokeJob = [2]string{"smoke.yml", "smoke"}

// releaseFiles are the workflows whose jobs run the release's steps:
// release.yml and the three it calls. ci.yml's full tier calls the same three,
// which is why they take RUNS_ON_RELEASE for every caller: their steps need gh
// and hfsprogs, which not every runner carries.
// offPool are the jobs allowed off the pool, and the one runner each must
// use; none of them may read RUNS_ON_RELEASE, so a variable can never send them
// to the pool. release.yml's sign job writes the release's private key to disk,
// and a self-hosted VM keeps its disk (#46). release.yml's image and draft hold
// the release's two write scopes (packages and contents), and run after the
// release's approval (#492); image-sign holds the identity token and the
// attestation write that sign what image pushed (#739). ci.yml's windows-update job
// runs installers on Windows, which no runner of the pool is (#477); it holds
// no secret, and runs on the full tier only (TestTheHeavyJobsAreFullTierOnly).
// ci.yml's go-windows job runs the tests whose answer is Windows's (#558,
// #564, #781), on the full tier only, and holds nothing
// (TestTheGoWindowsJobHoldsNothingAndRunsRealTests).
var offPool = map[[2]string]string{
	{"release.yml", "sign"}:       "ubuntu-latest",
	{"release.yml", "image"}:      "ubuntu-latest",
	{"release.yml", "image-sign"}: "ubuntu-latest",
	{"release.yml", "draft"}:      "ubuntu-latest",
	{"ci.yml", "windows-update"}:  "windows-latest",
	{"ci.yml", "go-windows"}:      "windows-latest",
}

var releaseFiles = map[string]bool{
	"release.yml": true, "dmg.yml": true, "appimage.yml": true, "linux-packages.yml": true,
}

// TestEveryJobRunsOnThePool. Every job here runs where runsOn, or
// releaseRunsOn in the release's files, or smokeRunsOn for smoke.yml's smoke
// job, sends it, written exactly. The rule is
// one expression rather than a set of acceptable labels because the other way
// is not checkable: a self-hosted runner does not have to be asked for as
// `self-hosted`, and `[linux, other-runner]` or `{ group: other-pool }` both
// reach one - with a fork's code, if the job runs on a pull request.
//
// **Read as GitHub reads it**: every workflow file, `.yaml` as well as `.yml`,
// parsed as YAML rather than matched line by line, so a quoted `"runs-on":` key
// and a job written as a flow mapping are read like any other; and a job that
// calls a reusable workflow names one in this directory, whose own jobs are
// checked here, or is refused. runsOnProblems is the rule, and
// TestTheRunsOnRuleRefusesEachWayRoundIt holds it to the ways a line-matching
// rule could be got round.
func TestEveryJobRunsOnThePool(t *testing.T) {
	dir := filepath.Join("..", "..", ".github", "workflows")
	files := workflowFiles(t, dir)
	local := map[string]bool{}
	for _, file := range files {
		local[filepath.Base(file)] = true
	}
	jobs := 0
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		problems, n := runsOnProblems(filepath.Base(file), raw, local)
		jobs += n
		for _, problem := range problems {
			t.Error(problem)
		}
	}
	if jobs == 0 {
		t.Fatal("no job found in .github/workflows, so this test checked nothing")
	}
	t.Logf("%d jobs read from %d workflow files", jobs, len(files))
}

// workflowFiles is every file GitHub would run as a workflow from dir: `.yml`
// and `.yaml` both. Skips where dir is absent (the image's build context).
func workflowFiles(t *testing.T, dir string) []string {
	t.Helper()
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s is not in this tree (the image's build context excludes .github), so the "+
			"workflows are UNCHECKED here: %v", dir, err)
	}
	var files []string
	for _, pattern := range []string{"*.yml", "*.yaml"} {
		matches, err := filepath.Glob(filepath.Join(dir, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	sort.Strings(files)
	return files
}

// runsOnProblems is what is wrong with where the jobs of one workflow run, and
// how many jobs it read. local names the workflow files in the same directory,
// which a job may call as a reusable workflow because their own jobs are held
// to this rule too; any other reusable workflow is refused.
func runsOnProblems(name string, raw []byte, local map[string]bool) ([]string, int) {
	var workflow struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	// **Strict, so that a key is read once.** sigs.k8s.io/yaml resolves keys
	// the YAML 1.1 way - `y`, `yes` and `on` are true, `n`, `no` and `off`
	// false - and keeps the last of two equal keys, so jobs `y:` and `yes:`
	// would be one job, the second, and a self-hosted `y` would run unseen; a
	// second `runs-on:` would hide the first the same way. GitHub
	// reads keys as strings. YAMLToJSONStrict refuses a duplicate, folded or
	// written, so neither reads as anything but a refusal.
	strict, err := yaml.YAMLToJSONStrict(raw)
	if err == nil {
		err = json.Unmarshal(strict, &workflow)
	}
	if err != nil {
		return []string{fmt.Sprintf("%s cannot be read as a workflow (%v), so where its jobs run is unchecked: "+
			"a key written twice, or two that YAML 1.1 reads as one (`y`/`yes`, `n`/`no`, `on`/`off`), "+
			"hides a job - rename it", name, err)}, 0
	}
	want, other, variable := runsOn, releaseRunsOn, "RUNS_ON"
	if releaseFiles[name] {
		want, other, variable = releaseRunsOn, runsOn, "RUNS_ON_RELEASE"
	}
	ids := make([]string, 0, len(workflow.Jobs))
	for id := range workflow.Jobs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var problems []string
	for _, id := range ids {
		job := workflow.Jobs[id]
		where := fmt.Sprintf("%s job %q", name, id)
		got, hasRunsOn := job["runs-on"]
		if (smokeJob == [2]string{name, id}) != (got == smokeRunsOn) {
			if got == smokeRunsOn {
				problems = append(problems, fmt.Sprintf("%s reads RUNS_ON_SMOKE, which only %s's %s job may: "+
					"its runners are one per VM, for the kind cluster - write `runs-on: %s`", where, smokeJob[0], smokeJob[1], want))
			} else {
				problems = append(problems, fmt.Sprintf("%s runs on %v: it starts a kind cluster, and reads "+
					"RUNS_ON_SMOKE so that two never share a VM of the pool - write `runs-on: %s`", where, got, smokeRunsOn))
			}
			continue
		}
		if got == smokeRunsOn {
			continue
		}
		if hosted, ok := offPool[[2]string{name, id}]; ok {
			if got != hosted {
				problems = append(problems, fmt.Sprintf("%s runs on %v: it is one of the jobs off the pool "+
					"(offPool), and runs on %s and nowhere else - write `runs-on: %s`", where, got, hosted, hosted))
			}
			continue
		}
		if uses, ok := job["uses"]; ok {
			// A reusable workflow's jobs choose their own runners, in a file
			// this test reads only when it is one of ours, here.
			const dir = "./.github/workflows/"
			path, _ := uses.(string)
			if !strings.HasPrefix(path, dir) || !local[strings.TrimPrefix(path, dir)] {
				problems = append(problems, fmt.Sprintf("%s calls the reusable workflow %v: its jobs choose their "+
					"own runners, which this test cannot read. Call one in "+
					".github/workflows (%s<file>), whose jobs are checked here, or run the steps in a job of "+
					"this file", where, uses, dir))
			}
			if hasRunsOn {
				problems = append(problems, fmt.Sprintf("%s has both uses: and runs-on:, which GitHub refuses", where))
			}
			continue
		}
		switch {
		case !hasRunsOn:
			problems = append(problems, fmt.Sprintf("%s has no runs-on and calls no workflow, so where it runs "+
				"cannot be named", where))
		case got == want:
		case got == other && releaseFiles[name]:
			problems = append(problems, fmt.Sprintf("%s reads RUNS_ON: this workflow's steps need gh and "+
				"hfsprogs, so its jobs read RUNS_ON_RELEASE - write `runs-on: %s`", where, want))
		case got == other:
			problems = append(problems, fmt.Sprintf("%s reads RUNS_ON_RELEASE, which only the release's "+
				"workflows (release.yml, dmg.yml, appimage.yml, linux-packages.yml) may - write `runs-on: %s`",
				where, want))
		default:
			problems = append(problems, fmt.Sprintf("%s runs on %v: every job here runs where %s says, and on a "+
				"GitHub-hosted runner when it is unset - write `runs-on: %s`", where, got, variable, want))
		}
	}
	return problems, len(ids)
}

// TestTheRunsOnRuleRefusesEachWayRoundIt. Each numbered case is a way a job
// could get past a line-matching version of the rule, and each has to be
// refused. The shapes after them are the ones the rule allows, so that refusing
// everything does not pass.
func TestTheRunsOnRuleRefusesEachWayRoundIt(t *testing.T) {
	local := map[string]bool{"ci.yml": true}
	// The expression without its fork test: a variable naming a self-hosted
	// runner would then send a fork's code to it.
	const noForkTest = "${{ vars.RUNS_ON && fromJSON(vars.RUNS_ON) || 'ubuntu-latest' }}"
	job := func(runs string) string { return "jobs:\n  build:\n    runs-on: " + runs + "\n" }
	for _, tc := range []struct {
		name, workflow string
		refused        bool
	}{
		{"1. a custom label shaped like a hosted one", job("ubuntu-other-runner"), true},
		{"3. a quoted runs-on key", "jobs:\n  build:\n    \"runs-on\": [self-hosted, other-runner]\n", true},
		{"4. a job written as a flow mapping", "jobs: { build: { runs-on: [self-hosted, other-runner], steps: [{ run: \"true\" }] } }\n", true},
		{"5. a job calling an external reusable workflow", "jobs:\n  build:\n    uses: someone/else/.github/workflows/build.yml@main\n", true},
		{"a reusable workflow outside this directory", "jobs:\n  build:\n    uses: ./elsewhere/build.yml\n", true},
		{"a local reusable workflow that is not there", "jobs:\n  build:\n    uses: ./.github/workflows/gone.yml\n", true},
		{"a runner group", job("{ group: other-pool }"), true},
		{"another expression", job("${{ matrix.os }}"), true},
		{"the expression without its fork test", job(noForkTest), true},
		{"the expression with a trailing word", job(runsOn + " x"), true},
		{"a self-hosted label list", job("[self-hosted, linux]"), true},
		{"a hosted runner", job("ubuntu-latest"), true},
		{"no runs-on at all", "jobs:\n  build:\n    steps: []\n", true},
		// The sixth: keys YAML 1.1 folds into one, and keys written twice - the last
		// one wins, and hides the first.
		{"6. jobs y and yes, read as one", "jobs:\n  y: { runs-on: [self-hosted, other-runner], steps: [{ run: \"true\" }] }\n" +
			"  yes: { runs-on: \"" + runsOn + "\", steps: [{ run: \"true\" }] }\n", true},
		{"6. jobs off and no, read as one", "jobs:\n  off: { runs-on: [self-hosted, other-runner] }\n  no: { runs-on: \"" + runsOn + "\" }\n", true},
		{"6. runs-on written twice", "jobs:\n  build:\n    runs-on: [self-hosted, other-runner]\n    runs-on: " + runsOn + "\n", true},
		{"6. a job id written twice", job("[self-hosted, other-runner]") + "  build:\n    runs-on: " + runsOn + "\n", true},
		{"the release's expression outside the release's files", job(releaseRunsOn), true},
		{"the expression", "on: push\n" + job(runsOn), false},
		{"the expression, as a flow mapping with a quoted key", "jobs: { build: { \"runs-on\": \"" + runsOn + "\" } }\n", false},
		{"a local reusable workflow", "jobs:\n  build:\n    uses: ./.github/workflows/ci.yml\n", false},
	} {
		problems, jobs := runsOnProblems("test.yml", []byte(tc.workflow), local)
		if jobs != 1 && !strings.HasPrefix(tc.name, "6.") {
			t.Errorf("%s: read %d jobs, want 1 (%v)", tc.name, jobs, problems)
		}
		if refused := len(problems) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, problems)
		}
	}

	// The release's expression: required in the release's files, refused in
	// every other file; a hosted or self-hosted literal refused in both.
	for _, tc := range []struct {
		name, file, workflow string
		refused              bool
	}{
		{"release's verify with the release's expression", "release.yml", job(releaseRunsOn), false},
		{"dmg with the release's expression", "dmg.yml", job(releaseRunsOn), false},
		{"appimage with the release's expression", "appimage.yml", job(releaseRunsOn), false},
		{"linux-packages with the release's expression", "linux-packages.yml", job(releaseRunsOn), false},
		{"release's verify with the ordinary expression", "release.yml", job(runsOn), true},
		{"dmg with the ordinary expression", "dmg.yml", job(runsOn), true},
		{"release's build on ubuntu-latest", "release.yml", job("ubuntu-latest"), true},
		{"release's build on a self-hosted label list", "release.yml", job("[self-hosted, linux, release]"), true},
		// The jobs off the pool: release.yml's sign, on ubuntu-latest only.
		{"release's sign on ubuntu-latest", "release.yml", "jobs:\n  sign:\n    runs-on: ubuntu-latest\n", false},
		{"release's sign on the release's expression", "release.yml", "jobs:\n  sign:\n    runs-on: \"" + releaseRunsOn + "\"\n", true},
		{"release's sign on a self-hosted label list", "release.yml", "jobs:\n  sign:\n    runs-on: [self-hosted, linux]\n", true},
		{"release's sign on another hosted image", "release.yml", "jobs:\n  sign:\n    runs-on: ubuntu-24.04\n", true},
		{"a job named sign in another file on ubuntu-latest", "ci.yml", "jobs:\n  sign:\n    runs-on: ubuntu-latest\n", true},
		// release.yml's image and draft, on ubuntu-latest only (#492): the
		// release's runner variable may not send them to the pool.
		{"release's image on ubuntu-latest", "release.yml", "jobs:\n  image:\n    runs-on: ubuntu-latest\n", false},
		{"release's image on the release's expression", "release.yml", "jobs:\n  image:\n    runs-on: \"" + releaseRunsOn + "\"\n", true},
		{"release's image on a self-hosted label list", "release.yml", "jobs:\n  image:\n    runs-on: [self-hosted, linux, release]\n", true},
		{"release's draft on ubuntu-latest", "release.yml", "jobs:\n  draft:\n    runs-on: ubuntu-latest\n", false},
		{"release's draft on the release's expression", "release.yml", "jobs:\n  draft:\n    runs-on: \"" + releaseRunsOn + "\"\n", true},
		{"release's draft on a self-hosted label list", "release.yml", "jobs:\n  draft:\n    runs-on: [self-hosted, linux, release]\n", true},
		{"a job named image in dmg.yml on ubuntu-latest", "dmg.yml", "jobs:\n  image:\n    runs-on: ubuntu-latest\n", true},
		// And ci.yml's windows-update, on windows-latest only (#477).
		{"ci's windows-update on windows-latest", "ci.yml", "jobs:\n  windows-update:\n    runs-on: windows-latest\n", false},
		{"ci's windows-update on the pool's expression", "ci.yml", "jobs:\n  windows-update:\n    runs-on: \"" + runsOn + "\"\n", true},
		{"ci's windows-update on a self-hosted label list", "ci.yml", "jobs:\n  windows-update:\n    runs-on: [self-hosted, windows]\n", true},
		{"ci's windows-update on another hosted image", "ci.yml", "jobs:\n  windows-update:\n    runs-on: windows-2022\n", true},
		{"a job named windows-update in another file on windows-latest", "smoke.yml", "jobs:\n  windows-update:\n    runs-on: windows-latest\n", true},
		{"another ci job on windows-latest", "ci.yml", "jobs:\n  go:\n    runs-on: windows-latest\n", true},
		{"ci's go-windows on windows-latest", "ci.yml", "jobs:\n  go-windows:\n    runs-on: windows-latest\n", false},
		{"ci's go-windows on the pool's expression", "ci.yml", "jobs:\n  go-windows:\n    runs-on: \"" + runsOn + "\"\n", true},
		{"ci's go-windows on a self-hosted label list", "ci.yml", "jobs:\n  go-windows:\n    runs-on: [self-hosted, windows]\n", true},
		{"the release's expression in ci.yml", "ci.yml", job(releaseRunsOn), true},
		{"the release's expression in smoke.yml", "smoke.yml", job(releaseRunsOn), true},
		// smoke.yml's smoke job, on RUNS_ON_SMOKE only (#691).
		{"smoke on the smoke's expression", "smoke.yml", "jobs:\n  smoke:\n    runs-on: \"" + smokeRunsOn + "\"\n", false},
		{"smoke on the pool's expression", "smoke.yml", "jobs:\n  smoke:\n    runs-on: \"" + runsOn + "\"\n", true},
		{"smoke on ubuntu-latest", "smoke.yml", "jobs:\n  smoke:\n    runs-on: ubuntu-latest\n", true},
		{"smoke on a self-hosted label list", "smoke.yml", "jobs:\n  smoke:\n    runs-on: [self-hosted, linux, kind]\n", true},
		{"another smoke.yml job on the smoke's expression", "smoke.yml", "jobs:\n  build:\n    runs-on: \"" + smokeRunsOn + "\"\n", true},
		{"a job named smoke in ci.yml on the smoke's expression", "ci.yml", "jobs:\n  smoke:\n    runs-on: \"" + smokeRunsOn + "\"\n", true},
		{"the smoke's expression in the release's files", "release.yml", job(smokeRunsOn), true},
	} {
		problems, _ := runsOnProblems(tc.file, []byte(tc.workflow), local)
		if refused := len(problems) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, problems)
		}
	}

	// 2. A workflow in a `.yaml` file: GitHub runs it, so it is read.
	dir := t.TempDir()
	for name, body := range map[string]string{
		"ok.yml":    job(runsOn),
		"evil.yaml": job("[self-hosted, other-runner]"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var refused []string
	for _, file := range workflowFiles(t, dir) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if problems, _ := runsOnProblems(filepath.Base(file), raw, nil); len(problems) > 0 {
			refused = append(refused, filepath.Base(file))
		}
	}
	if len(refused) != 1 || refused[0] != "evil.yaml" {
		t.Errorf("2. a .yaml workflow: refused %v, want evil.yaml alone", refused)
	}
}

// steps returns a job's steps.
func steps(job map[string]any) []map[string]any {
	raw, _ := job["steps"].([]any)
	out := make([]map[string]any, 0, len(raw))
	for _, s := range raw {
		m, _ := s.(map[string]any)
		out = append(out, m)
	}
	return out
}

// stepWhere is the index of a job's first step for which match holds, or -1.
func stepWhere(job map[string]any, match func(step map[string]any) bool) int {
	for i, s := range steps(job) {
		if match(s) {
			return i
		}
	}
	return -1
}

// runs matches a step whose run: script carries want.
func runs(want string) func(map[string]any) bool {
	return func(s map[string]any) bool {
		run, _ := s["run"].(string)
		return strings.Contains(run, want)
	}
}

// moves matches an upload-artifact or download-artifact step (by action) for
// the artifact named name.
func moves(action, name string) func(map[string]any) bool {
	return func(s map[string]any) bool {
		uses, _ := s["uses"].(string)
		with, _ := s["with"].(map[string]any)
		return strings.HasPrefix(uses, "actions/"+action+"@") && fmt.Sprint(with["name"]) == name
	}
}

// TestEveryBinaryThatShipsEmbedsTheConsole. A kubetower.exe built on a checkout
// where nothing built the console embeds the web/dist/.gitkeep placeholder,
// passes every other read-back, and opens on "The front end is not in this
// binary". cmd/ktbuild refuses such a build (console.go); this holds the
// workflows to giving it the console, and to opening what they ship:
//
//   - ci.yml: the web job hands the console it built to `setup` and
//     `platforms`, both of which need it and download it before cmd/ktbuild
//     runs; the setup job writes the notices into it, and after building reads
//     back the kubetower.exe inside the setup;
//   - release.yml: the archives job builds the console before the first
//     binary; the setup job reads the zip's binary back for the console before
//     wrapping it, and the setup's own payload after.
func TestEveryBinaryThatShipsEmbedsTheConsole(t *testing.T) {
	const console = "console-${{ github.run_number }}"
	ci := workflowJobs(t, "ci.yml")

	web := ci["web"]
	build := stepWhere(web, func(s map[string]any) bool { return s["id"] == "build" && s["run"] == "pnpm run build" })
	upload := stepWhere(web, moves("upload-artifact", console))
	switch {
	case build < 0:
		t.Error("ci.yml's web job has no `pnpm run build` step with id build, which the hand-off is gated on")
	case upload < 0:
		t.Errorf("ci.yml's web job does not upload %s", console)
	case upload < build:
		t.Error("ci.yml's web job uploads the console before it builds it")
	default:
		with := steps(web)[upload]["with"].(map[string]any)
		path := fmt.Sprint(with["path"])
		for _, want := range []string{"web/dist/ui", "web/build/third-party-npm.json"} {
			if !strings.Contains(path, want) {
				t.Errorf("ci.yml's web job hands over %q, without %s", path, want)
			}
		}
		if cond := fmt.Sprint(steps(web)[upload]["if"]); !strings.Contains(cond, "steps.build.outcome == 'success'") ||
			!strings.Contains(cond, "needs.detect.outputs.full == 'yes'") {
			t.Errorf("ci.yml's web job hands the console over if %q: not on a build that worked, or not on the full "+
				"tier, whose setup and platforms take it", cond)
		}
		// A missing bundle fails here, by name, rather than as a download
		// error two jobs later.
		if got := fmt.Sprint(with["if-no-files-found"]); got != "error" {
			t.Errorf("ci.yml's web job hands the console over with if-no-files-found: %s, not error", got)
		}
		// As long as the setup it feeds: release.yml's verify answers a failed
		// full tier with `gh run rerun <id> --failed`, which does not re-run a
		// web job that passed, so a shorter-lived console breaks that advice.
		keep := fmt.Sprint(with["retention-days"])
		setupUpload := stepWhere(ci["setup"], moves("upload-artifact", "kubetower-setup-0.0.0-ci.${{ github.run_number }}"))
		if setupUpload < 0 {
			t.Error("ci.yml's setup job no longer uploads kubetower-setup-0.0.0-ci.<run>, which this compares against")
		} else if want := fmt.Sprint(steps(ci["setup"])[setupUpload]["with"].(map[string]any)["retention-days"]); keep != want {
			t.Errorf("ci.yml keeps the console %s days and the setup %s: a `gh run rerun --failed` of setup or "+
				"platforms after the console expires finds nothing to download", keep, want)
		}
	}

	for job, ktbuild := range map[string]string{
		"setup":     "go run ./cmd/ktbuild -os windows -arch amd64 -setup ",
		"platforms": "go run ./cmd/ktbuild -os ",
	} {
		j, ok := ci[job]
		if !ok {
			t.Errorf("ci.yml has no %s job", job)
			continue
		}
		if !slices.Contains(needs(j), "web") {
			t.Errorf("ci.yml's %s job does not need web, so the console may not exist yet: %v", job, needs(j))
		}
		down := stepWhere(j, func(s map[string]any) bool {
			with, _ := s["with"].(map[string]any)
			return moves("download-artifact", console)(s) && fmt.Sprint(with["path"]) == "web"
		})
		link := stepWhere(j, runs(ktbuild))
		switch {
		case down < 0:
			t.Errorf("ci.yml's %s job does not download %s into web/", job, console)
		case link < 0:
			t.Errorf("ci.yml's %s job no longer runs %q", job, ktbuild)
		case link < down:
			t.Errorf("ci.yml's %s job runs cmd/ktbuild before it has the console", job)
		}
	}

	// platforms needs web for the console, and not a green web: `!cancelled()`
	// keeps a lint failure there from skipping every target, and `needs.go.result`
	// keeps the success check on go that `!cancelled()` would otherwise drop.
	// setup's own `if` is pinned by TestTheSetupJobIsNotOnEveryPullRequest.
	const platformsIf = "${{ !cancelled() && needs.go.result == 'success' && " +
		"needs.detect.outputs.go == 'yes' && needs.detect.outputs.full == 'yes' }}"
	if got := fmt.Sprint(ci["platforms"]["if"]); got != platformsIf {
		t.Errorf("ci.yml's platforms job runs if %q, not %q", got, platformsIf)
	}

	setup := ci["setup"]
	down := stepWhere(setup, moves("download-artifact", console))
	notices := stepWhere(setup, runs("go run ./cmd/ktnotices -npm web/build/third-party-npm.json -o web/dist/ui/THIRD_PARTY_NOTICES.txt"))
	link := stepWhere(setup, runs("go run ./cmd/ktbuild -os windows -arch amd64 -setup "))
	payload := stepWhere(setup, runs(`go run ./cmd/ktbuild -check-console "$exe"`))
	switch {
	case notices < 0:
		t.Error("ci.yml's setup job does not write THIRD_PARTY_NOTICES.txt into the console")
	case !(down < notices && notices < link):
		t.Error("ci.yml's setup job writes the notices outside the window between the download and the build")
	case payload < 0:
		t.Error("ci.yml's setup job does not read the setup's own kubetower.exe back for the console")
	case payload < link:
		t.Error("ci.yml's setup job checks the setup's payload before it has built the setup")
	}

	release := workflowJobs(t, "release.yml")
	archives := release["archives"]
	spa := stepWhere(archives, runs("pnpm run build)\n"))
	index := stepWhere(archives, runs("test -f web/dist/ui/index.html"))
	first := stepWhere(archives, runs("go run ./cmd/ktbuild "))
	switch {
	case spa < 0 || index < 0:
		t.Error("release.yml's archives job does not build the console and prove index.html exists")
	case first < 0:
		t.Error("release.yml's archives job no longer builds through cmd/ktbuild")
	case !(spa < first && index < first):
		t.Error("release.yml's archives job builds a binary before the console exists")
	}

	text := jobText(release["setup"])
	stage := strings.Index(text, "go run ./cmd/ktbuild -check-console stage/kubetower.exe\n")
	wrap := strings.Index(text, "go run ./cmd/ktbuild -os windows -arch amd64 -setup -stage ")
	inside := strings.Index(text, `go run ./cmd/ktbuild -check-console "$exe"`)
	switch {
	case stage < 0:
		t.Error("release.yml's setup job does not read the zip's kubetower.exe back for the console")
	case wrap < 0:
		t.Error("release.yml's setup job no longer wraps the zip's binary with -stage")
	case stage > wrap:
		t.Error("release.yml's setup job checks the zip's binary for the console after wrapping it")
	case inside < 0:
		t.Error("release.yml's setup job does not read the setup's own kubetower.exe back for the console")
	case inside < wrap:
		t.Error("release.yml's setup job checks the setup's payload before it has built the setup")
	}
	for _, tool := range []string{"7z", "find", "grep", "awk"} {
		if !regexp.MustCompile(`TOOLS: .*\b` + tool + `\b`).MatchString(text) {
			t.Errorf("release.yml's setup job calls %s and its tool check does not list it", tool)
		}
	}

	// The listing of the setup is an assertion, name by name, in both
	// workflows: a grep for any one of the names would pass a setup that
	// lost the others. Each name is matched as a whole
	// last field of `7z l`, not as a substring, and grep reads the listing
	// from a process substitution, which shellcheck asks for (SC2337): these
	// steps run without pipefail, so a grep -q at the end of a pipe could not
	// fail them, but under pipefail it can stop its writer early and fail one.
	const each = "for f in kubetower.exe LICENSE LICENSING.md THIRD_PARTY_NOTICES.txt; do\n" +
		"  grep -qxF -- \"$f\" < <(awk '{print $NF}' <<< \"$list\") || {"
	for file, job := range map[string]map[string]any{"ci.yml": ci["setup"], "release.yml": release["setup"]} {
		text := jobText(job)
		listed := strings.Index(text, `list=$(7z l "`)
		asserted := strings.Index(text, each)
		opened := strings.Index(text, `go run ./cmd/ktbuild -check-console "$exe"`)
		switch {
		case listed < 0 || asserted < 0:
			t.Errorf("%s's setup job does not assert that the setup installs each of its five files", file)
		case !(listed < asserted && asserted < opened):
			t.Errorf("%s's setup job asserts the listing out of order with the payload check", file)
		}
	}
}

// TestTheSmokeJobKeepsItsPasswordToItself. smoke.yml draws a password for the
// run, starts the built binary with its hash, and signs a browser in against a
// kind cluster. What it must hold is held here, because a workflow is the one
// file no other test reads:
//
//   - a runner that may be self-hosted, and so a run that shares its VM: a kind
//     cluster named for the run and deleted by that name, a console port
//     drawn for the run rather than fixed; kind checked against its checksum;
//   - the binary built in `task build`'s order, so the SPA is embedded;
//   - the password masked before anything else touches it, exported by the e2e
//     step alone, never put in an `env:` block, which the log prints, and never
//     passed on through GITHUB_ENV or GITHUB_OUTPUT under any name;
//   - no trace recorded, because a trace holds the session cookie;
//   - nothing uploaded unless the search for the password and the session has
//     passed, and nothing uploaded that the search was not given;
//   - a search whose exit status is its finding, with no way round it;
//   - the kind cluster deleted whatever happened.
//
// TestTheSmokeRuleRefusesEachWayRoundIt holds this to a set of mutations.
func TestTheSmokeJobKeepsItsPasswordToItself(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "smoke.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("smoke.yml is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range smokeProblems(raw) {
		t.Error(problem)
	}
}

// smokeProblems is what is wrong with smoke.yml, by the rules above.
func smokeProblems(raw []byte) []string {
	var doc struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return []string{fmt.Sprintf("smoke.yml: %v", err)}
	}
	job, ok := doc.Jobs["smoke"]
	if !ok {
		return []string{"smoke.yml has no smoke job"}
	}
	var problems []string
	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if got := fmt.Sprint(job["runs-on"]); got != smokeRunsOn {
		fail("smoke.yml's job runs on %s, not where RUNS_ON_SMOKE says (%s)", got, smokeRunsOn)
	}
	jobEnv, _ := job["env"].(map[string]any)
	// The cluster is the run's own: two runs on one VM must never name the
	// same one, and the teardown deletes it by this name.
	if name := fmt.Sprint(jobEnv["KIND_CLUSTER"]); !strings.Contains(name, "${{ github.run_id }}") ||
		!strings.Contains(name, "${{ github.run_attempt }}") {
		fail("smoke.yml's KIND_CLUSTER (%s) is not named for the run and its attempt", name)
	}
	if jobEnv["KT_E2E_PASSWORD"] != nil {
		fail("smoke.yml sets KT_E2E_PASSWORD for the whole job")
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fmt.Sprint(jobEnv["KIND_SHA256"])) {
		fail("smoke.yml's KIND_SHA256 is not a sha256: %v", jobEnv["KIND_SHA256"])
	}

	// Which steps hold a secret: they name it, read the file it is kept in, or
	// the file the session values are kept in.
	holds := regexp.MustCompile(`\$word\b|KT_E2E_PASSWORD|\$SMOKE/password|session-values`)
	passesOn := regexp.MustCompile(`GITHUB_ENV|GITHUB_OUTPUT`)

	steps, _ := job["steps"].([]any)
	var holders, scanRoots []string
	var uploadPaths []string
	drawn, checked, untraced, scanned, uploadGated, teardown := false, false, false, false, false, false
	for _, step := range steps {
		m, _ := step.(map[string]any)
		run, _ := m["run"].(string)
		name := fmt.Sprint(m["name"])
		when := fmt.Sprint(m["if"])
		env, _ := m["env"].(map[string]any)
		if env["KT_E2E_PASSWORD"] != nil {
			fail("smoke.yml's step %q puts KT_E2E_PASSWORD in an env: block, which the log prints", name)
		}
		if strings.Contains(run, "KT_E2E_PASSWORD") {
			holders = append(holders, fmt.Sprint(m["id"]))
		}
		if holds.MatchString(run) && passesOn.MatchString(run) {
			fail("smoke.yml's step %q holds the password or the session and writes GITHUB_ENV or "+
				"GITHUB_OUTPUT, which would hand it to every later step", name)
		}

		if draw := strings.Index(run, "word=$(openssl rand"); draw >= 0 {
			drawn = true
			const mask = `echo "::add-mask::$word"`
			at := strings.Index(run, mask)
			first := strings.Index(run[draw+len("word="):], "$word")
			if at < 0 || first < 0 || draw+len("word=")+first != at+len(`echo "::add-mask::`) {
				fail("smoke.yml does something with the password before `%s`, or never masks it", mask)
			}
		}
		if strings.Contains(run, "sha256sum --check --strict") && strings.Contains(run, "KIND_SHA256") {
			fetch, check, place := strings.Index(run, "curl "), strings.Index(run, "sha256sum --check"), strings.Index(run, "install ")
			checked = fetch >= 0 && fetch < check && check < place
		}
		if strings.Contains(run, "go run ./cmd/ktbuild") {
			web, notices, api := strings.Index(run, "pnpm build"), strings.Index(run, "./cmd/ktnotices"),
				strings.Index(run, "./cmd/ktbuild")
			if web < 0 || notices < 0 || !(web < notices && notices < api) {
				fail("smoke.yml does not build in `task build`'s order (build:web, build:notices, build:api)")
			}
		}
		if m["id"] == "e2e" {
			untraced = fmt.Sprint(env["KT_E2E_TRACE"]) == "off" && env["KT_E2E_SESSION_VALUES"] != nil
			// The path's status is kept across the line that tidies its log, and
			// is the step's: a red path must not read green.
			if !strings.Contains(run, `| tee "$SMOKE/e2e.log" || status=$?`) ||
				!strings.HasSuffix(strings.TrimSpace(run), `exit "$status"`) {
				fail("smoke.yml's e2e step does not end on the browser path's own exit status")
			}
		}
		if m["id"] == "scan" {
			scanned = true
			scanRoots = scanArguments(run)
			if when != "always()" {
				fail("smoke.yml's scan runs if %q, not always()", when)
			}
			if m["continue-on-error"] != nil {
				fail("smoke.yml's scan has continue-on-error, so a hit would not fail the job")
			}
			if !strings.HasPrefix(run, "set -eu\n") {
				fail("smoke.yml's scan does not start with `set -eu`")
			}
			if n := strings.Count(run, "sys.exit("); n != 1 || !strings.Contains(run, "sys.exit(1 if found else 0)") {
				fail("smoke.yml's scan exits other than by `sys.exit(1 if found else 0)` (%d exits)", n)
			}
			if n := strings.Count(run, "exit 0"); n != 1 ||
				!strings.Contains(run, `[ -s "$SMOKE/password" ] || { echo "no password was drawn, so there is nothing to search for"; exit 0; }`) {
				fail("smoke.yml's scan has an `exit 0` other than the one for a run that drew no password")
			}
			if strings.Contains(run, "|| true") || strings.Contains(run, "set +e") {
				fail("smoke.yml's scan swallows its own exit status")
			}
			for _, want := range []string{`"$SMOKE/password"`, `"$SMOKE/session-values"`} {
				if !strings.Contains(run, want) {
					fail("smoke.yml's scan is not given %s", want)
				}
			}
		}
		if strings.HasPrefix(fmt.Sprint(m["uses"]), "actions/upload-artifact@") {
			uploadGated = strings.Contains(when, "steps.scan.outcome == 'success'")
			with, _ := m["with"].(map[string]any)
			for _, line := range strings.Split(fmt.Sprint(with["path"]), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					uploadPaths = append(uploadPaths, line)
				}
			}
		}
		if when == "always()" && strings.Contains(run, `kind delete cluster --name "$KIND_CLUSTER"`) {
			teardown = true
		}
		if strings.Contains(run, "kind create cluster") && !strings.Contains(run, `kind create cluster --name "$KIND_CLUSTER"`) {
			fail("smoke.yml's step %q creates a kind cluster under a name that is not this run's", name)
		}
		if fixedPort.MatchString(run) {
			fail("smoke.yml's step %q starts the console on a fixed port, which a second run on the VM would hold", name)
		}
	}
	if len(holders) != 1 || holders[0] != "e2e" {
		fail("KT_E2E_PASSWORD is handled by the steps %v; want the e2e step alone", holders)
	}
	if !drawn {
		fail("smoke.yml draws no password with `word=$(openssl rand`")
	}
	if !checked {
		fail("smoke.yml does not check kind against KIND_SHA256 between downloading and installing it")
	}
	if !untraced {
		fail("smoke.yml's e2e step does not set KT_E2E_TRACE=off and KT_E2E_SESSION_VALUES: a trace holds the session")
	}
	if !scanned {
		fail("smoke.yml has no step with id scan")
	}
	if !uploadGated {
		fail("smoke.yml uploads an artifact without waiting for the search to pass")
	}
	for _, path := range uploadPaths {
		if !withinAny(path, scanRoots) {
			fail("smoke.yml uploads %q, which the search (%v) was not given", path, scanRoots)
		}
	}
	if !teardown {
		fail("smoke.yml does not delete this run's kind cluster ($KIND_CLUSTER) in an always() step")
	}
	return problems
}

// fixedPort is a console started on a port written into the workflow: given
// to KT_LISTEN on any host spelling, or to the CONSOLE it would be derived from.
var fixedPort = regexp.MustCompile(`(KT_LISTEN|CONSOLE)=["']?[^"'\s$]*:[0-9]+`)

// scanArguments is what the scan's `python3 -` is given, unquoted, less the
// first two (the password and the session values, which are what it looks for).
func scanArguments(run string) []string {
	for _, line := range strings.Split(run, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "python3 - ") {
			continue
		}
		fields := strings.Fields(strings.TrimSuffix(strings.TrimPrefix(line, "python3 - "), "<<'PY'"))
		var out []string
		for _, f := range fields {
			out = append(out, strings.Trim(f, `"`))
		}
		if len(out) > 2 {
			return out[2:]
		}
	}
	return nil
}

func withinAny(path string, roots []string) bool {
	path = strings.TrimSuffix(path, "/")
	for _, root := range roots {
		root = strings.TrimSuffix(root, "/")
		if path == root || strings.HasPrefix(path, root+"/") {
			return true
		}
	}
	return false
}

// TestTheSmokeRuleRefusesEachWayRoundIt. Thirteen mutations of smoke.yml, each
// applied here to the file as it stands, and
// each has to be refused. The file itself has to pass, so that refusing
// everything does not.
func TestTheSmokeRuleRefusesEachWayRoundIt(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "smoke.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("smoke.yml is not in this tree (the image's build context excludes .github): %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if problems := smokeProblems(raw); len(problems) > 0 {
		t.Fatalf("smoke.yml itself is refused: %v", problems)
	}
	const mask = "          echo \"::add-mask::$word\"\n"
	const devpassword = "          printf '%s' \"$word\" > \"$SMOKE/password\"\n" +
		"          printf \"KT_STATE_DIR='%s'\\n\" \"$SMOKE/state\" > \"$SMOKE/console.env\"\n" +
		"          printf '%s\\n' \"$word\" | go run ./cmd/devpassword -env \"$SMOKE/console.env\"\n"
	for _, tc := range []struct{ name, old, new string }{
		{"1. the mask moved after devpassword", mask + devpassword, devpassword + mask},
		{"2. KT_E2E_PASSWORD in the job's env", "    env:\n      # This run's own cluster", "    env:\n      KT_E2E_PASSWORD: x\n      # This run's own cluster"},
		{"3. KT_E2E_PASSWORD through GITHUB_ENV", mask, mask + "          echo \"KT_E2E_PASSWORD=$word\" >> \"$GITHUB_ENV\"\n"},
		{"4. the upload not waiting for the search", "if: failure() && steps.scan.outcome == 'success'", "if: failure()"},
		{"5. a teardown with no if", "        if: always()\n        env:\n          SCAN:", "        env:\n          SCAN:"},
		{"6. a teardown skipped on cancel", "        if: always()\n        env:\n          SCAN:", "        if: success() || failure()\n        env:\n          SCAN:"},
		{"7. the build without pnpm build", "(cd web && pnpm build)", "true"},
		{"8. another runner", "runs-on: " + smokeRunsOn, "runs-on: ubuntu-latest"},
		{"8. the pool's runners, which share a VM two by two", "runs-on: " + smokeRunsOn, "runs-on: " + runsOn},
		{"9. the password echoed before the mask", mask, "          echo \"drew $word\"\n" + mask},
		{"10. the password through GITHUB_ENV under another name", mask, mask + "          echo \"PW=$word\" >> \"$GITHUB_ENV\"\n"},
		{"11. the search forced to pass", "sys.exit(1 if found else 0)", "sys.exit(0)"},
		{"12. an upload wider than the search", "path: web/test-results/", "path: web/"},
		{"13. no checksum on kind", "          echo \"${KIND_SHA256}  $RUNNER_TEMP/kind\" | sha256sum --check --strict\n", ""},
		// And the ways round the other rules, beside those thirteen.
		{"traces recorded again", "          KT_E2E_TRACE: 'off'\n", ""},
		{"the search's status swallowed", "<<'PY'\n", "<<'PY' || true\n"},
		{"the search not run on a failure", "        id: scan\n        if: always()", "        id: scan"},
		{"the browser path's status dropped", `exit "$status"`, "exit 0"},
		{"the session values not searched", `"$SMOKE/session-values" web/test-results`, `web/test-results`},
		// And the ways round sharing the pool's VM.
		{"one cluster name for every run", "KIND_CLUSTER: kt-smoke-${{ github.run_id }}-${{ github.run_attempt }}", "KIND_CLUSTER: kind"},
		{"a cluster named without the attempt", "KIND_CLUSTER: kt-smoke-${{ github.run_id }}-${{ github.run_attempt }}", "KIND_CLUSTER: kt-smoke-${{ github.run_id }}"},
		{"the cluster created under a fixed name", `kind create cluster --name "$KIND_CLUSTER"`, "kind create cluster --name kind"},
		{"the teardown deleting another cluster", `kind delete cluster --name "$KIND_CLUSTER" --kubeconfig`, "kind delete cluster --name kind --kubeconfig"},
		{"the console on a fixed port", `KT_LISTEN="127.0.0.1:$port"`, "KT_LISTEN=127.0.0.1:5823"},
		{"the console on a fixed port, another spelling", `KT_LISTEN="127.0.0.1:$port"`, "KT_LISTEN=:5823"},
		{"the console's address fixed", `CONSOLE="http://127.0.0.1:$port"`, `CONSOLE="http://localhost:5823"`},
	} {
		if strings.Count(text, tc.old) != 1 {
			t.Errorf("%s: %q is not in smoke.yml exactly once, so the mutation was not applied", tc.name, tc.old)
			continue
		}
		mutated := strings.Replace(text, tc.old, tc.new, 1)
		problems := smokeProblems([]byte(mutated))
		if len(problems) == 0 {
			t.Errorf("%s: not refused", tc.name)
			continue
		}
		t.Logf("%s: refused - %s", tc.name, problems[0])
	}
}

// TestTheCIImageIsTheRunsOwn. The pool's runners share one docker daemon, so
// a fixed image name like `kubetower:ci` is every job's to remove or overwrite,
// and a run can lose its own image minutes after loading it. So ci.yml's image
// job:
//
//   - names its image and its container after the run and the attempt, in the
//     job's env, and builds under that name;
//   - refers to them by those variables in every step, and to no fixed
//     `kubetower:ci` or `kt-ci` name, in a script, an env (the workflow's, the
//     job's or a step's) or a with: value;
//   - runs the image with --pull never, so a missing image is never looked
//     for on Docker Hub;
//   - removes both itself, in a last step that runs whatever happened, and
//     whose removal is a command rather than a comment;
//
// and no workflow script prunes the daemon or removes an image, a container,
// a volume or a network its own job did not name (dockerRemovalProblems).
// TestTheCIImageRuleRefusesEachWayRoundIt holds the ways round it.
func TestTheCIImageIsTheRunsOwn(t *testing.T) {
	ci := false
	for _, file := range workflowFiles(t, filepath.Join("..", "..", ".github", "workflows")) {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(file)
		ci = ci || name == "ci.yml"
		for _, problem := range ciImageFileProblems(name, raw) {
			t.Errorf("%s: %s", name, problem)
		}
	}
	if !ci {
		t.Error("there is no ci.yml among the workflows, so its image job is unchecked")
	}
}

// workflowDoc is the part of a workflow these rules read: its env and its jobs.
type workflowDoc struct {
	Env  map[string]any            `json:"env"`
	Jobs map[string]map[string]any `json:"jobs"`
}

// ciImageFileProblems is what TestTheCIImageIsTheRunsOwn refuses in one
// workflow file: ci.yml's image job against ciImageProblems, and in every
// file, each job's docker removals against dockerRemovalProblems.
func ciImageFileProblems(file string, raw []byte) []string {
	var doc workflowDoc
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return []string{err.Error()}
	}
	var out []string
	if file == "ci.yml" {
		out = append(out, ciImageProblems(doc)...)
	}
	for _, name := range slices.Sorted(maps.Keys(doc.Jobs)) {
		job := doc.Jobs[name]
		for _, problem := range dockerRemovalProblems(ownNames[file+" "+name], dockerBinaries(doc.Env, job), scripts(job)) {
			out = append(out, fmt.Sprintf("job %s: %s", name, problem))
		}
	}
	return out
}

// ownNames are the only arguments a workflow may hand a docker removal, by
// workflow file and job: each names something that job created, under a name
// no other run shares, so the same variable set to a fixed name in another job
// or another workflow is refused. KT_CI_IMAGE and KT_CI_CONTAINER are ci.yml's
// image job's (run id and attempt, held by ciImageProblems), KT_CI_VALKEY_NAME
// and KT_CI_POSTGRES_NAME ci.yml's Go job's (run id, attempt and runner), and REF the image
// release.yml's image job built and pushed, under a name no other run shares.
// TOOLS_IMAGE and TOOLS_CONTAINER are tools-image.yml's check job's (run id,
// attempt and matrix index, in the job's env).
// BUILDER is tools-image.yml's publish job's buildx builder, the name
// setup-buildx-action drew for it (builder-<uuid>), removed with the job's
// own config.
// A new one is added here, under its job, with its reason.
var ownNames = map[string]map[string]bool{
	"ci.yml image":            {`"$KT_CI_IMAGE"`: true, `"$KT_CI_CONTAINER"`: true},
	"ci.yml go":               {`"$KT_CI_VALKEY_NAME"`: true, `"$KT_CI_POSTGRES_NAME"`: true},
	"release.yml image":       {`"$REF"`: true},
	"tools-image.yml check":   {`"$TOOLS_IMAGE"`: true, `"$TOOLS_CONTAINER"`: true},
	"tools-image.yml publish": {`"$BUILDER"`: true},
}

var (
	// dockerCommand is where a docker command can start: the binary, by name
	// or by path, or a variable that may hold it ($D, ${D}, "${D[@]}").
	dockerCommand = regexp.MustCompile(`\bdocker\s+|\$\{?([A-Za-z_][A-Za-z0-9_]*)(?:\[[@*]\])?\}?"?\s+`)
	// dockerValueOptions are docker's global options that take a value, so
	// that `docker -H host rmi x` is read past the host to the subcommand.
	dockerValueOptions = map[string]bool{
		"-H": true, "--host": true, "-c": true, "--context": true, "--config": true,
		"-l": true, "--log-level": true, "--tlscacert": true, "--tlscert": true, "--tlskey": true,
	}
	// dockerObjects are removed by `docker <object> rm` or `remove`: the
	// daemon's own objects, a buildx builder, and a context, a plugin and the
	// swarm's services, stacks and secrets.
	dockerObjects = map[string]bool{
		"image": true, "container": true, "volume": true, "network": true,
		"buildx": true, "context": true, "plugin": true, "service": true, "stack": true, "secret": true,
	}
	// composeValueOptions are `docker compose`'s options that take a value, so
	// that `docker compose -p name down` is read past the name to `down`.
	composeValueOptions = map[string]bool{
		"-f": true, "--file": true, "-p": true, "--project-name": true, "--project-directory": true,
		"--env-file": true, "--profile": true, "--ansi": true, "--progress": true, "--parallel": true,
	}
	// removalValueOptions are a removal's options that take a value, so that
	// the value is not read as what it removes: `compose down --rmi all`,
	// `--timeout 5`, `buildx rm --builder b`.
	removalValueOptions = map[string]bool{"--rmi": true, "-t": true, "--timeout": true, "--builder": true}
	// redirection is a word that opens a shell redirection: `>`, `2>&1`,
	// `&>`, `>>`, `<`, a here-document. Its target is the rest of the word, or
	// the next word when the rest is empty, and neither is an argument.
	redirection = regexp.MustCompile(`^(?:[0-9]+|&)?(?:<<<|<<|<>|<&|<|>>|>&|>\||>)`)
	// dockerOnly are subcommands no other tool takes first, so a variable
	// followed by one is docker, whatever it was set to.
	dockerOnly = map[string]bool{
		"rmi": true, "image": true, "container": true, "volume": true, "network": true,
		"system": true, "builder": true, "buildx": true,
	}
	// assignment is `NAME=value` in a script, and holdsDocker a value that is
	// the docker binary: `docker`, a path to it, `$(command -v docker)`, or an
	// array or a string that starts with it.
	assignment  = regexp.MustCompile(`(?m)(?:^|[\s;&|(])([A-Za-z_][A-Za-z0-9_]*)=([^;&|\n]*)`)
	holdsDocker = regexp.MustCompile(`^["'(]*(?:\$\((?:command\s+-v|which|type\s+-P)\s+)?(?:[\w./-]*/)?docker(?:$|[\s"')])`)
)

// dockerBinaries are the variables a job sets to the docker binary, in the
// workflow's, the job's or a step's env:, or by assignment in a script, so
// that `$D rm x` is read as the `docker rm x` it is.
func dockerBinaries(workflowEnv map[string]any, job map[string]any) map[string]bool {
	out := map[string]bool{}
	envs := []any{workflowEnv, job["env"]}
	for _, s := range steps(job) {
		envs = append(envs, s["env"])
	}
	for _, env := range envs {
		m, _ := env.(map[string]any)
		for name, value := range m {
			if holdsDocker.MatchString(fmt.Sprint(value)) {
				out[name] = true
			}
		}
	}
	for _, script := range scripts(job) {
		for _, m := range assignment.FindAllStringSubmatch(script, -1) {
			if holdsDocker.MatchString(strings.TrimSpace(m[2])) {
				out[m[1]] = true
			}
		}
	}
	return out
}

// dockerRemovalProblems is every prune, and every removal whose argument is
// not one of own, in the given scripts (as scripts returns them, with
// comments dropped). A docker command is read past its global options, under
// the binary's name or a variable holding it (binaries), with its
// redirections and their targets taken out; a removal is `rm`, `rmi`, `rm`
// and `remove` on one of dockerObjects, and `compose down` or `compose rm`. A
// removal with no argument at all is the `| xargs docker rm` form, or a
// compose project's every object, and is refused with the rest.
func dockerRemovalProblems(own, binaries map[string]bool, scripts []string) []string {
	bare := func(word string) string { return strings.Trim(word, `"'`) }
	var out []string
	for _, script := range scripts {
		for _, line := range strings.Split(script, "\n") {
			for _, loc := range dockerCommand.FindAllStringSubmatchIndex(line, -1) {
				rest := line[loc[1]:commandEnd(line, loc[1])]
				words := withoutRedirections(strings.Fields(rest))
				command := words[skipOptions(words, dockerValueOptions):]
				first := func(n int) string {
					if n < len(command) {
						return bare(command[n])
					}
					return ""
				}
				if loc[2] >= 0 {
					name := line[loc[2]:loc[3]]
					if !binaries[name] && !strings.EqualFold(name, "docker") && !dockerOnly[first(0)] {
						continue
					}
				}
				what := strings.TrimSpace(line[loc[0]:loc[1]] + rest)
				if slices.ContainsFunc(command, func(w string) bool { return bare(w) == "prune" }) {
					out = append(out, fmt.Sprintf("%q prunes the daemon the pool shares, taking other runs' images", what))
					continue
				}
				var args []string
				switch {
				case first(0) == "rm" || first(0) == "rmi":
					args = command[1:]
				case dockerObjects[first(0)] && (first(1) == "rm" || first(1) == "remove"):
					args = command[2:]
				case first(0) == "compose":
					sub := command[1+skipOptions(command[1:], composeValueOptions):]
					if len(sub) == 0 || (bare(sub[0]) != "down" && bare(sub[0]) != "rm") {
						continue
					}
					args = sub[1:]
				default:
					continue
				}
				targets := 0
				bad := ""
				for i := 0; i < len(args); i++ {
					arg := args[i]
					if strings.HasPrefix(arg, "-") {
						option, _, inline := strings.Cut(bare(arg), "=")
						if !inline && removalValueOptions[option] {
							i++
						}
						continue
					}
					targets++
					if !own[arg] {
						bad = arg
						break
					}
				}
				if bad != "" || targets == 0 {
					out = append(out, fmt.Sprintf("%q removes what this job did not name itself (%s)", what, cmp.Or(bad, "no argument")))
				}
			}
		}
	}
	return out
}

// commandEnd is where the command that starts at line[start:] ends: at the
// first |, ;, &, ) or backquote, except the & of a redirection (`2>&1`,
// `&>`), which joins a file descriptor and ends nothing. Quotes are not read,
// so that a removal inside `sh -c '...'` is still a removal.
func commandEnd(line string, start int) int {
	for i := start; i < len(line); i++ {
		switch line[i] {
		case '|', ';', ')', '`':
			return i
		case '&':
			if (i > 0 && (line[i-1] == '>' || line[i-1] == '<')) || (i+1 < len(line) && line[i+1] == '>') {
				continue
			}
			return i
		}
	}
	return len(line)
}

// withoutRedirections is a command's words without its redirections and
// their targets, wherever they stand: the shell takes them out before the
// command sees its arguments.
func withoutRedirections(words []string) []string {
	var out []string
	for i := 0; i < len(words); i++ {
		if m := redirection.FindString(words[i]); m != "" {
			if m == words[i] {
				i++ // the target is the next word
			}
			continue
		}
		out = append(out, words[i])
	}
	return out
}

// skipOptions is how many of words are options, read with valueOptions taking
// the word after them unless written --option=value.
func skipOptions(words []string, valueOptions map[string]bool) int {
	i := 0
	for i < len(words) && strings.HasPrefix(strings.Trim(words[i], `"'`), "-") {
		option, _, inline := strings.Cut(strings.Trim(words[i], `"'`), "=")
		i++
		if !inline && valueOptions[option] {
			i++
		}
	}
	return min(i, len(words))
}

// runsCommand is whether script runs want as a command of its own: at the
// start of a line or after an operator, outside quotes, followed by a blank,
// a redirection or nothing. `echo 'docker image rm x'` runs echo.
func runsCommand(script, want string) bool {
	for _, cmd := range commands(script) {
		if rest, ok := strings.CutPrefix(cmd, want); ok && (rest == "" || strings.ContainsRune(" \t<>", rune(rest[0]))) {
			return true
		}
	}
	return false
}

// commands splits a script into its simple commands, trimmed: at a newline
// or an unquoted ;, |, &, ( or ), with quotes and backslashes read as
// stripComment reads them, and the & of a redirection left where it is.
func commands(script string) []string {
	var out []string
	var quote rune
	escaped := false
	start := 0
	for i, r := range script {
		switch {
		case escaped:
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '&' && ((i > 0 && (script[i-1] == '>' || script[i-1] == '<')) || (i+1 < len(script) && script[i+1] == '>')):
		case strings.ContainsRune("\n;|&()", r):
			out = append(out, strings.TrimSpace(script[start:i]))
			start = i + 1
		}
	}
	out = append(out, strings.TrimSpace(script[start:]))
	return slices.DeleteFunc(out, func(s string) bool { return s == "" })
}

// scripts is a job's run: scripts, each as script reads it.
func scripts(job map[string]any) []string {
	var out []string
	for _, s := range steps(job) {
		if run, ok := s["run"].(string); ok {
			out = append(out, script(run))
		}
	}
	return out
}

// script is one run: script as the shell reads it: comments dropped and
// backslash-continued lines joined, so a word in a comment is not a command
// and a command split over lines is read whole.
func script(run string) string {
	var b strings.Builder
	for _, line := range strings.Split(run, "\n") {
		line = strings.TrimRight(stripComment(line), " \t")
		if cont, ok := strings.CutSuffix(line, `\`); ok {
			b.WriteString(cont + " ")
			continue
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// stripComment drops a shell comment from one line: a # that starts a word -
// at the start of the line, or after a blank or an operator - outside quotes
// and not escaped. A backslash escapes the next character outside quotes and
// inside double quotes, never inside single quotes.
func stripComment(line string) string {
	var quote rune
	escaped := false
	prev := ' '
	for i, r := range line {
		switch {
		case escaped:
			escaped = false
			prev = 'x' // an escaped character is part of a word, whatever it is
			continue
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '\'' || r == '"':
			quote = r
		case r == '#' && strings.ContainsRune(" \t;&|()<>", prev):
			return line[:i]
		}
		prev = r
	}
	return line
}

func TestStripCommentReadsTheShellsQuoting(t *testing.T) {
	for _, tc := range []struct{ line, want string }{
		{`# all of it`, ``},
		{`docker rmi x # why`, `docker rmi x `},
		{`true;# docker rmi x`, `true;`},
		{`true&&# docker rmi x`, `true&&`},
		{`(# docker rmi x`, `(`},
		{`echo "#"; docker rmi x`, `echo "#"; docker rmi x`},
		{`echo '#'; docker rmi x`, `echo '#'; docker rmi x`},
		{`echo "\" # "; docker rmi x`, `echo "\" # "; docker rmi x`},
		{`echo \"# x`, `echo \"# x`},
		{`echo \# docker rmi x`, `echo \# docker rmi x`},
		{`echo a\ #b`, `echo a\ #b`},
		{`echo '\' # c`, `echo '\' `},
		{`echo "\\" # c`, `echo "\\" `},
		{`echo $# ${#x}`, `echo $# ${#x}`},
	} {
		if got := stripComment(tc.line); got != tc.want {
			t.Errorf("stripComment(%q) = %q, want %q", tc.line, got, tc.want)
		}
	}
}

// ciImageProblems is what is wrong with ci.yml's image job against
// TestTheCIImageIsTheRunsOwn.
func ciImageProblems(doc workflowDoc) []string {
	job, ok := doc.Jobs["image"]
	if !ok {
		return []string{"ci.yml has no image job"}
	}
	var out []string
	env, _ := job["env"].(map[string]any)
	for name, prefix := range map[string]string{"KT_CI_IMAGE": "kubetower:ci-", "KT_CI_CONTAINER": "kt-ci-"} {
		v := fmt.Sprint(env[name])
		if !strings.HasPrefix(v, prefix) || !strings.Contains(v, "${{ github.run_id }}") || !strings.Contains(v, "${{ github.run_attempt }}") {
			out = append(out, fmt.Sprintf("the image job's env %s is %q, not %s<run id>-<attempt>", name, v, prefix))
		}
	}
	// Everything the job hands a command: its scripts without their comments,
	// the workflow's and the job's env: values, and every env: and with: value
	// of its steps.
	run := scripts(job)
	handed := slices.Clone(run)
	for _, m := range []map[string]any{doc.Env, env} {
		for _, v := range m {
			handed = append(handed, fmt.Sprint(v))
		}
	}
	built := false
	for _, s := range steps(job) {
		for _, key := range []string{"env", "with"} {
			m, _ := s[key].(map[string]any)
			for _, v := range m {
				handed = append(handed, fmt.Sprint(v))
			}
		}
		uses, _ := s["uses"].(string)
		if !strings.HasPrefix(uses, "docker/build-push-action@") {
			continue
		}
		built = true
		with, _ := s["with"].(map[string]any)
		if tags := fmt.Sprint(with["tags"]); tags != "${{ env.KT_CI_IMAGE }}" {
			out = append(out, fmt.Sprintf("the image job builds under %q, not ${{ env.KT_CI_IMAGE }}", tags))
		}
	}
	if !built {
		out = append(out, "the image job has no docker/build-push-action step")
	}
	fixed := regexp.MustCompile(`(?m)kubetower:ci(?:[^-]|$)|\bkt-ci(?:[^-]|$)`)
	for _, text := range handed {
		for _, m := range fixed.FindAllString(text, -1) {
			out = append(out, fmt.Sprintf("the image job names %q, a fixed name another job can remove or take", strings.TrimSpace(m)))
		}
	}
	dockerRun := regexp.MustCompile(`\bdocker\s+run\b[^|;&)\n]*`)
	runs := 0
	for _, script := range run {
		for _, m := range dockerRun.FindAllString(script, -1) {
			runs++
			if !strings.Contains(m, `"$KT_CI_IMAGE"`) {
				out = append(out, fmt.Sprintf("a docker run in the image job does not name \"$KT_CI_IMAGE\": %s", m))
			}
			if !strings.Contains(m, "--pull never") {
				out = append(out, fmt.Sprintf("a docker run in the image job does not say --pull never: %s", m))
			}
		}
	}
	if runs == 0 {
		out = append(out, "the image job runs its image nowhere")
	}
	all := steps(job)
	if len(all) == 0 {
		return append(out, "the image job has no steps")
	}
	// The clean-up as the shell reads it: a removal commented out, or
	// quoted as another command's argument, removes nothing.
	last := all[len(all)-1]
	lastRun, _ := last["run"].(string)
	cleanup := script(lastRun)
	cond := strings.TrimSpace(fmt.Sprint(last["if"]))
	if inner, ok := strings.CutPrefix(cond, "${{"); ok {
		cond = strings.TrimSpace(strings.TrimSuffix(inner, "}}"))
	}
	if cond != "always()" ||
		!runsCommand(cleanup, `docker image rm "$KT_CI_IMAGE"`) ||
		!runsCommand(cleanup, `docker rm -f "$KT_CI_CONTAINER"`) {
		out = append(out, "the image job's last step is not an if: always() step removing \"$KT_CI_IMAGE\" and \"$KT_CI_CONTAINER\"")
	}
	return out
}

// TestTheCIImageRuleRefusesEachWayRoundIt. Each way round
// TestTheCIImageIsTheRunsOwn, written into a copy of a real workflow, is
// refused; and each ordinary spelling beside them is accepted, since a guard
// that refused everything would pass the first half alone.
func TestTheCIImageRuleRefusesEachWayRoundIt(t *testing.T) {
	text := map[string]string{}
	for _, file := range []string{"ci.yml", "release.yml"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", file))
		if errors.Is(err, fs.ErrNotExist) {
			t.Skipf("%s is not in this tree (the image's build context excludes .github): %v", file, err)
		}
		if err != nil {
			t.Fatal(err)
		}
		text[file] = string(raw)
		if problems := ciImageFileProblems(file, raw); len(problems) > 0 {
			t.Fatalf("%s itself is refused: %v", file, problems)
		}
	}
	// Most cases add lines to the image job's clean-up, beside its own
	// removal; the others edit what they name.
	const cleanup = "          docker image rm \"$KT_CI_IMAGE\" >/dev/null 2>&1 || true\n"
	add := func(lines ...string) []string {
		s := cleanup
		for _, line := range lines {
			s += "          " + line + "\n"
		}
		return []string{cleanup, s}
	}
	const jobEnv = "      KT_CI_CONTAINER: kt-ci-${{ github.run_id }}-${{ github.run_attempt }}\n"
	type mutation struct {
		name, file string
		edits      []string // old, new, old, new...
	}
	// A refusal names the reason it is refused for: a guard that refused it
	// for another reason would pass with the hole this row is about open.
	type refusal struct {
		name, file, reason string
		edits              []string
	}
	notNamed := func(what string) string { return "removes what this job did not name itself (" + what + ")" }
	const (
		prunes    = "prunes the daemon the pool shares"
		fixedName = "a fixed name another job can remove or take"
		noCleanup = "the image job's last step is not an if: always() step"
	)
	refused := []refusal{
		// The removal forms.
		{"image remove", "ci.yml", notNamed("$(docker"), add(`docker image remove $(docker images -q)`)},
		{"container remove", "ci.yml", notNamed("x"), add(`docker container remove x`)},
		{"a host before rmi", "ci.yml", notNamed("x"), add(`docker -H tcp://127.0.0.1:2375 rmi x`)},
		{"a host before image rm", "ci.yml", notNamed("x"), add(`docker --host tcp://127.0.0.1:2375 image rm x`)},
		{"a host= before rmi", "ci.yml", notNamed("x"), add(`docker --host=tcp://127.0.0.1:2375 rmi x`)},
		{"a context and debug before rm", "ci.yml", notNamed("x"), add(`docker -D --context other rm -f x`)},
		{"volume rm", "ci.yml", notNamed("$(docker"), add(`docker volume rm $(docker volume ls -q)`)},
		{"volume remove", "ci.yml", notNamed("v"), add(`docker volume remove v`)},
		{"network rm", "ci.yml", notNamed("n"), add(`docker network rm n`)},
		{"a variable's rmi", "ci.yml", notNamed("x"), add(`D=docker`, `$D rmi x`)},
		{"a variable's image rm, set nowhere", "ci.yml", notNamed("x"), add(`"$D" image rm x`)},
		{"a variable's rm", "ci.yml", notNamed("x"), add(`D=docker`, `${D} rm -f x`)},
		{"a variable's rm, set by command -v", "ci.yml", notNamed("x"), add(`D=$(command -v docker)`, `"$D" rm -f x`)},
		{"an array's rm", "ci.yml", notNamed("x"), add(`D=(docker -H tcp://127.0.0.1:2375)`, `"${D[@]}" rm -f x`)},
		{"a variable's rm, set in the job's env", "ci.yml", notNamed("x"),
			append([]string{jobEnv, jobEnv + "      DK: docker\n"}, add(`$DK rm -f x`)...)},
		{"a variable's prune", "ci.yml", prunes, add(`$D system prune -af`)},
		// Each job's own names, and nobody else's.
		{"$REF in ci.yml", "ci.yml", notNamed(`"$REF"`), add(`docker image rm "$REF"`)},
		{"$REF in another job of release.yml", "release.yml", notNamed(`"$REF"`),
			[]string{"            case \"$REF\" in\n", "            docker image rm \"$REF\"\n            case \"$REF\" in\n"}},
		{"the Go job's valkey in the image job", "ci.yml", notNamed(`"$KT_CI_VALKEY_NAME"`), add(`docker rm -f "$KT_CI_VALKEY_NAME"`)},
		// A fixed name in any env the image job reads.
		{"a fixed name in the job's env", "ci.yml", fixedName, []string{jobEnv, jobEnv + "      OTHER: kubetower:ci\n"}},
		{"a fixed name in the workflow's env", "ci.yml", fixedName, []string{"\njobs:\n", "\nenv:\n  OTHER: kubetower:ci\njobs:\n"}},
		{"a fixed container name in the job's env", "ci.yml", fixedName, []string{jobEnv, jobEnv + "      OTHER: kt-ci\n"}},
		// The clean-up's removal commented out.
		{"the image removal commented out", "ci.yml", noCleanup, []string{cleanup, "          # docker image rm \"$KT_CI_IMAGE\" >/dev/null 2>&1 || true\n"}},
		{"the image removal commented out after a ;", "ci.yml", noCleanup, []string{cleanup, "          true;# docker image rm \"$KT_CI_IMAGE\" >/dev/null 2>&1 || true\n"}},
		// A quote escaped inside double quotes does not end them.
		{"a removal after an escaped quote", "ci.yml", notNamed("x"), add(`echo "\" # "; docker rmi x`)},
		// And the forms refused before, still refused.
		{"image rm of every image", "ci.yml", notNamed("$(docker"), add(`docker image rm $(docker images -q)`)},
		{"rm of every container", "ci.yml", notNamed("$(docker"), add(`docker rm -f $(docker ps -aq)`)},
		{"rmi -f of every image", "ci.yml", notNamed("$(docker"), add(`docker rmi -f $(docker images -q)`)},
		{"xargs rmi", "ci.yml", notNamed("no argument"), add(`docker images -q | xargs -r docker rmi`)},
		{"an own name, then every image", "ci.yml", notNamed("$(docker"), add(`docker rmi "$KT_CI_IMAGE" $(docker images -q)`)},
		{"a continued rmi", "ci.yml", notNamed("x"), add(`docker \`, `  rmi x`)},
		{"rmi through sh -c", "ci.yml", notNamed("x'"), add(`sh -c 'docker rmi x'`)},
		{"system prune", "ci.yml", prunes, add(`docker system prune -af`)},
		{"image prune", "ci.yml", prunes, add(`docker image prune -af`)},
		{"container prune", "ci.yml", prunes, add(`docker container prune -f`)},
		{"builder prune", "ci.yml", prunes, add(`docker builder prune -af`)},
		{"a removal after a quoted #", "ci.yml", notNamed("x"), add(`echo "#"; docker rmi x`)},
		// A redirection and its target are not where the arguments end.
		{"a removal after a redirection", "ci.yml", notNamed("x"), add(`docker rmi "$KT_CI_IMAGE" >/dev/null x`)},
		{"a removal after 2>&1", "ci.yml", notNamed("x"), add(`docker rmi "$KT_CI_IMAGE" 2>&1 x`)},
		// The compose and buildx removals, and the other objects' rm.
		{"compose down", "ci.yml", notNamed("no argument"), add(`docker compose down --rmi all -v`)},
		{"compose rm", "ci.yml", notNamed("no argument"), add(`docker compose -p other rm -f`)},
		{"buildx rm", "ci.yml", notNamed("x"), add(`docker buildx rm x`)},
		{"context rm", "ci.yml", notNamed("x"), add(`docker context rm x`)},
		{"plugin rm", "ci.yml", notNamed("x"), add(`docker plugin rm x`)},
		{"service rm", "ci.yml", notNamed("x"), add(`docker service rm x`)},
		{"stack rm", "ci.yml", notNamed("x"), add(`docker stack rm x`)},
		{"secret remove", "ci.yml", notNamed("x"), add(`docker secret remove x`)},
		// The clean-up's removal echoed rather than run.
		{"the image removal echoed", "ci.yml", noCleanup, []string{cleanup, "          echo 'docker image rm \"$KT_CI_IMAGE\"'\n"}},
	}
	accepted := []mutation{
		{"an own name, forced, with a host", "ci.yml", add(`docker -H unix:///var/run/docker.sock rm --force "$KT_CI_CONTAINER"`)},
		{"an own name through a variable", "ci.yml", add(`D=docker`, `"$D" image remove "$KT_CI_IMAGE"`)},
		{"a variable that is not docker, removing a file", "ci.yml", add(`$SUDO rm -rf "$RUNNER_TEMP/x"`)},
		{"a removal in a comment", "ci.yml", add(`echo "a # b" # docker rmi x`)},
		{"docker run --rm", "ci.yml", add(`docker run --rm --pull never "$KT_CI_IMAGE" --version`)},
		{"docker --config, not a removal", "ci.yml", add(`docker --config "$RUNNER_TEMP/cfg" image inspect "$KT_CI_IMAGE"`)},
		{"a directory named after docker", "ci.yml", add(`cfg=$(mktemp -d "$RUNNER_TEMP/docker-config.XXXXXX")`, `rm -rf "$cfg"`)},
		{"an own name, a redirection's target apart", "ci.yml", add(`docker rm -f "$KT_CI_CONTAINER" 2> /dev/null`)},
		{"an own name, &> before it", "ci.yml", add(`docker &>/dev/null image rm "$KT_CI_IMAGE"`)},
	}
	apply := func(tc mutation) (string, bool) {
		mutated := text[tc.file]
		for i := 0; i+1 < len(tc.edits); i += 2 {
			if strings.Count(mutated, tc.edits[i]) != 1 {
				t.Errorf("%s: %q is not in %s exactly once, so the mutation was not applied", tc.name, tc.edits[i], tc.file)
				return "", false
			}
			mutated = strings.Replace(mutated, tc.edits[i], tc.edits[i+1], 1)
		}
		return mutated, true
	}
	for _, tc := range refused {
		mutated, ok := apply(mutation{tc.name, tc.file, tc.edits})
		if !ok {
			continue
		}
		problems := ciImageFileProblems(tc.file, []byte(mutated))
		if !slices.ContainsFunc(problems, func(p string) bool { return strings.Contains(p, tc.reason) }) {
			t.Errorf("%s: not refused with %q: %q", tc.name, tc.reason, problems)
			continue
		}
		t.Logf("%s: refused - %q", tc.name, problems)
	}
	for _, tc := range accepted {
		mutated, ok := apply(tc)
		if !ok {
			continue
		}
		if problems := ciImageFileProblems(tc.file, []byte(mutated)); len(problems) > 0 {
			t.Errorf("%s: refused, though it removes nothing of another run's: %v", tc.name, problems)
		}
	}
}

// TestAReleaseTagIsBareSemver. A release tag is `0.1.0` or `0.1.0-rc.4`, never
// `v0.1.0`: the v is not part of a semantic version.
// release.yml holds that in two places, and both only ever run from a tag, so
// this is the one check on them before the day of a release:
//
//  1. its push trigger starts on a tag that begins with a digit and not on a
//     `v` tag, matched as GitHub matches it (`*` stops at `/`, like path.Match);
//  2. verify's own tag check - the `if ! [[ "$tag" =~ ... ]]` block, run as it
//     stands in the file, by bash - accepts the two bare forms, refuses `v0.1.0`
//     with a sentence that names `0.1.0`, and refuses `0.1`.
func TestAReleaseTagIsBareSemver(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("release.yml is not in this tree (the image's build context excludes .github), so its tag form is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}

	// 1. The trigger. `on:` reads as the key `true` (YAML 1.1), so both.
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	on, _ := doc["on"].(map[string]any)
	if on == nil {
		on, _ = doc["true"].(map[string]any)
	}
	push, _ := on["push"].(map[string]any)
	patterns, _ := push["tags"].([]any)
	if len(patterns) == 0 {
		t.Fatalf("release.yml's push trigger names no tag pattern (%v), so what starts a release is unchecked", on)
	}
	if len(push) != 1 {
		t.Errorf("release.yml's push trigger has %v besides tags; a release starts from a tag only", push)
	}
	starts := func(tag string) bool {
		for _, p := range patterns {
			if ok, err := path.Match(fmt.Sprint(p), tag); err != nil {
				t.Fatalf("tag pattern %q: %v", p, err)
			} else if ok {
				return true
			}
		}
		return false
	}
	for tag, want := range map[string]bool{"0.1.0": true, "0.1.0-rc.4": true, "v0.1.0": false, "v0.1.0-rc.4": false} {
		if got := starts(tag); got != want {
			t.Errorf("release.yml's push trigger %v on tag %q starts a run: %v, want %v", patterns, tag, got, want)
		}
	}

	// 2. The check itself, cut out of verify's step and run.
	jobs := workflowJobs(t, "release.yml")
	i := stepWhere(jobs["verify"], runs(`[[ "$tag" =~ `))
	if i < 0 {
		t.Fatal(`release.yml's verify job has no step matching the tag with [[ "$tag" =~ ... ]]`)
	}
	script, _ := steps(jobs["verify"])[i]["run"].(string)
	lines := strings.Split(script, "\n")
	from, to := -1, -1
	for n, line := range lines {
		trimmed := strings.TrimSpace(line)
		if from < 0 && strings.HasPrefix(trimmed, `if ! [[ "$tag" =~ `) {
			from = n
		}
		if from >= 0 && n > from && line == lines[from][:len(lines[from])-len(strings.TrimLeft(lines[from], " "))]+"fi" {
			to = n
			break
		}
	}
	if from < 0 || to < 0 {
		t.Fatalf("could not cut the tag check out of verify's step (from %d, to %d):\n%s", from, to, script)
	}
	check := strings.Join(lines[from:to+1], "\n")
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so release.yml's tag check is UNCHECKED: %v", err)
	}
	for _, c := range []struct {
		tag    string
		accept bool
		names  string
	}{
		{"0.1.0", true, ""},
		{"0.1.0-rc.4", true, ""},
		{"v0.1.0", false, "bare semver, 0.1.0,"},
		{"0.1", false, ""},
		{"0.1.0 -X main.x=y", false, ""},
		{"1.2.3\n", false, ""},
	} {
		out, err := exec.Command(bash, "-c", "set -eu\ntag=$1\n"+check+"\necho ACCEPTED", "check", c.tag).CombinedOutput()
		accepted := err == nil && strings.Contains(string(out), "ACCEPTED")
		if accepted != c.accept {
			t.Errorf("release.yml's tag check on %q: accepted %v, want %v (%v): %s", c.tag, accepted, c.accept, err, out)
		}
		if !c.accept && !strings.Contains(string(out), "::error::") {
			t.Errorf("release.yml's tag check refused %q without an ::error:: line: %s", c.tag, out)
		}
		if c.names != "" && !strings.Contains(string(out), c.names) {
			t.Errorf("release.yml's tag check refused %q without naming the bare form (%q): %s", c.tag, c.names, out)
		}
	}
}

// TestATagIsOnMainOrItsReleaseBranch. verify builds a tag whose commit is on
// main, or on the release branch of the tag's own minor - release-0.3 for
// 0.3.1 - and nothing else, and says which in its `on` output: the release
// branch when it holds the commit, main otherwise. Its block, from the fetch of
// main to the line that writes `on`, is cut out of the file and run by bash in
// a clone of a scratch repository holding main, release-0.3 and a branch
// nobody released.
func TestATagIsOnMainOrItsReleaseBranch(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	i := stepWhere(jobs["verify"], runs(`git merge-base --is-ancestor HEAD`))
	if i < 0 {
		t.Fatal("release.yml's verify job has no step checking where the tagged commit is")
	}
	script, _ := steps(jobs["verify"])[i]["run"].(string)
	from := strings.Index(script, "git fetch --no-tags --quiet origin +refs/heads/main")
	const last = `echo "on=$on" >> "$GITHUB_OUTPUT"` + "\n"
	to := strings.Index(script, last)
	if to >= 0 {
		to += len(last)
	}
	if from < 0 || to < from {
		t.Fatalf("could not cut the ancestry check out of verify's step (from %d, to %d):\n%s", from, to, script)
	}
	check := script[from:to]
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so release.yml's ancestry check is UNCHECKED: %v", err)
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("no git here, so release.yml's ancestry check is UNCHECKED: %v", err)
	}

	dir := t.TempDir()
	git := func(in string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = in
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	origin, work, clone := filepath.Join(dir, "origin.git"), filepath.Join(dir, "work"), filepath.Join(dir, "clone")
	git(dir, "init", "-q", "--bare", "-b", "main", origin)
	git(dir, "init", "-q", "-b", "main", work)
	commit := func(msg string) string {
		git(work, "commit", "-q", "--allow-empty", "-m", msg)
		return git(work, "rev-parse", "HEAD")
	}
	released := commit("0.3.0")
	git(work, "switch", "-q", "-c", "release-0.3")
	patch := commit("a fix for 0.3.1")
	git(work, "switch", "-q", "main")
	next := commit("a feature for 0.4.0")
	git(work, "switch", "-q", "-c", "experiment", released)
	stray := commit("never reviewed")
	// ls-remote matches by the tail of the ref: this branch answers a query
	// for refs/heads/release-0.5, and must not pass for it.
	git(work, "switch", "-q", "-c", "x/refs/heads/release-0.5", released)
	suffixed := commit("on a branch named like release-0.5")
	git(work, "push", "-q", origin, "main", "release-0.3", "experiment", "x/refs/heads/release-0.5")
	git(dir, "clone", "-q", origin, clone)

	for _, c := range []struct {
		tag, head, on string
	}{
		{"0.4.0", next, "main"},
		{"0.3.0", released, "release-0.3"},
		{"0.3.5", next, "main"},
		{"0.3.1", patch, "release-0.3"},
		{"0.3.1-rc.1", patch, "release-0.3"},
		{"0.4.1", patch, ""},
		{"0.3.2", stray, ""},
		{"0.5.1", suffixed, ""},
	} {
		git(clone, "checkout", "-q", "--detach", c.head)
		output := filepath.Join(t.TempDir(), "output")
		cmd := exec.Command(bash, "-c", "set -eu\ntag=$1\nhead=$2\n"+check, "check", c.tag, c.head)
		cmd.Dir = clone
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+output)
		out, err := cmd.CombinedOutput()
		written, _ := os.ReadFile(output)
		want := "tag=" + c.tag + "\nsha=" + c.head + "\non=" + c.on + "\n"
		switch {
		case c.on != "" && (err != nil || string(written) != want):
			t.Errorf("%s on %s: want it accepted, writing %q, not %q (%v): %s", c.tag, c.head[:8], want, written, err, out)
		case c.on == "" && (err == nil || !strings.Contains(string(out), "::error::") || !strings.Contains(string(out), "on neither main nor")):
			t.Errorf("%s on %s: want it refused with an ::error:: naming main and its release branch (%v): %s", c.tag, c.head[:8], err, out)
		}
	}

	// An origin that cannot be asked is an error of its own, never read as
	// "not there": a git on PATH whose ls-remote exits 128.
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	wrap := t.TempDir()
	wrapper := "#!/bin/sh\n[ \"$1\" = ls-remote ] && { echo 'fatal: unable to access origin' >&2; exit 128; }\nexec " +
		real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(wrap, "git"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	git(clone, "checkout", "-q", "--detach", stray)
	cmd := exec.Command(bash, "-c", "set -eu\ntag=$1\nhead=$2\n"+check, "check", "0.3.2", stray)
	cmd.Dir = clone
	cmd.Env = append(os.Environ(), "PATH="+wrap+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_OUTPUT="+filepath.Join(t.TempDir(), "output"))
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "::error::could not ask origin whether release-0.3 exists (git ls-remote exit 128)") {
		t.Errorf("an origin that cannot be asked: want it refused with \"could not ask origin\" (%v): %s", err, out)
	}
}

// TestTheAdviceDispatchesOnTheTaggedBranch. When the tagged commit has no
// green ci or security run, verify says what to run. A dispatch runs on a
// branch's HEAD, so it names the branch the commit was found on: release-0.3
// when it holds the commit, main otherwise - never main for a patch, which
// would prove a commit the tag is not on. advise() is cut out of the step and
// run by bash against a gh that answers with a canned run.
func TestTheAdviceDispatchesOnTheTaggedBranch(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	i := stepWhere(jobs["verify"], runs("advise() {"))
	if i < 0 {
		t.Fatal("release.yml's verify job has no step defining advise()")
	}
	step := steps(jobs["verify"])[i]
	env, _ := step["env"].(map[string]any)
	if got := fmt.Sprint(env["BRANCH"]); got != "${{ steps.tag.outputs.on }}" {
		t.Errorf("verify's advice step takes BRANCH from %q, not from the tag step's `on`", got)
	}
	script, _ := step["run"].(string)
	from := strings.Index(script, "advise() {")
	to := strings.Index(script[max(from, 0):], "\n}\n")
	if from < 0 || to < 0 {
		t.Fatalf("could not cut advise() out of verify's step:\n%s", script)
	}
	advise := script[from : from+to+len("\n}\n")]
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so release.yml's advice is UNCHECKED: %v", err)
	}
	stub := t.TempDir()
	if err := os.WriteFile(filepath.Join(stub, "gh"), []byte("#!/bin/sh\nprintf '%s' \"$GH_LAST\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ branch, last, want string }{
		{"release-0.3", "", "gh workflow run ci.yml --ref release-0.3 -R o/r"},
		{"release-0.3", "42 success", "gh workflow run ci.yml --ref release-0.3 -R o/r"},
		{"main", "", "gh workflow run ci.yml --ref main -R o/r"},
	} {
		cmd := exec.Command(bash, "-c", "set -eu\n"+advise+"\nadvise ci.yml")
		cmd.Env = append(os.Environ(), "PATH="+stub+string(os.PathListSeparator)+os.Getenv("PATH"),
			"BRANCH="+c.branch, "GH_LAST="+c.last, "SHA=0123abcd", "REPO=o/r")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), c.want) {
			t.Errorf("advise on %s with the last run %q: want %q (%v): %s", c.branch, c.last, c.want, err, out)
		}
	}
}

// TestTheReleaseBuildsFromCachesMadeForIt. The pool keeps the runner user's Go
// module and build caches between jobs, any job on the machine may write to
// them, and Go does not check a cached entry again when it reuses it. So every
// release job that compiles what ships, or the tool that wraps it, points
// GOMODCACHE and GOCACHE at fresh directories under the job's temp before its
// first `go` command, checks every module against go.sum before it builds, and
// removes those directories in an always() step at its end.
func TestTheReleaseBuildsFromCachesMadeForIt(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	for _, name := range []string{"archives", "setup"} {
		job, ok := jobs[name]
		if !ok {
			t.Errorf("release.yml has no %s job", name)
			continue
		}
		for _, problem := range freshCacheProblems(job) {
			t.Errorf("release.yml %s: %s", name, problem)
		}
	}
}

// freshCacheProblems says what a job lacks of the fresh-cache rule above.
func freshCacheProblems(job map[string]any) []string {
	var out []string
	fresh := stepWhere(job, func(s map[string]any) bool {
		run, _ := s["run"].(string)
		return strings.Contains(run, `GOMODCACHE=$root/mod`) && strings.Contains(run, `GOCACHE=$root/build`) &&
			strings.Contains(run, `root="$RUNNER_TEMP/`) && strings.Contains(run, "$GITHUB_ENV")
	})
	verify := stepWhere(job, runs("go mod verify"))
	firstGo := stepWhere(job, func(s map[string]any) bool {
		run, _ := s["run"].(string)
		return strings.Contains(run, "go run ") || strings.Contains(run, "go build ")
	})
	switch {
	case fresh < 0:
		out = append(out, "no step points GOMODCACHE and GOCACHE under $RUNNER_TEMP through $GITHUB_ENV")
	case firstGo >= 0 && fresh > firstGo:
		out = append(out, "the caches are made after the first go command")
	}
	switch {
	case verify < 0:
		out = append(out, "no step runs `go mod verify`")
	case fresh >= 0 && verify < fresh:
		out = append(out, "`go mod verify` runs before the caches are made, so it checks the shared ones")
	case firstGo >= 0 && verify > firstGo:
		out = append(out, "`go mod verify` runs after the first go command")
	}
	all := steps(job)
	if len(all) == 0 {
		return append(out, "no steps")
	}
	last := all[len(all)-1]
	run, _ := last["run"].(string)
	if fmt.Sprint(last["if"]) != "always()" || !strings.Contains(run, `root="$RUNNER_TEMP/`) || !strings.Contains(run, "rm -rf") {
		out = append(out, "its last step is not an always() step removing the caches under $RUNNER_TEMP")
	}
	return out
}

// The rule refuses each way round it: no fresh caches, a verify against the
// shared ones, and no removal at the end.
func TestTheFreshCacheRuleRefusesEachWayRoundIt(t *testing.T) {
	fresh := map[string]any{"run": "root=\"$RUNNER_TEMP/go-x\"\necho \"GOMODCACHE=$root/mod\"\necho \"GOCACHE=$root/build\" >> \"$GITHUB_ENV\""}
	verify := map[string]any{"run": "go mod download\ngo mod verify"}
	build := map[string]any{"run": "go run ./cmd/ktbuild -os linux"}
	clean := map[string]any{"if": "always()", "run": "root=\"$RUNNER_TEMP/go-x\"\nrm -rf \"$root\""}
	job := func(s ...map[string]any) map[string]any {
		raw := make([]any, len(s))
		for i := range s {
			raw[i] = s[i]
		}
		return map[string]any{"steps": raw}
	}
	if got := freshCacheProblems(job(fresh, verify, build, clean)); len(got) != 0 {
		t.Fatalf("a job that keeps the rule is refused: %v", got)
	}
	for name, j := range map[string]map[string]any{
		"no fresh caches":         job(verify, build, clean),
		"verify on shared caches": job(verify, fresh, build, clean),
		"no verify":               job(fresh, build, clean),
		"verify after the build":  job(fresh, build, verify, clean),
		"no removal":              job(fresh, verify, build),
		"removal not always":      job(fresh, verify, build, map[string]any{"run": clean["run"]}),
	} {
		if len(freshCacheProblems(j)) == 0 {
			t.Errorf("%s: the rule let it through", name)
		}
	}
}

// TestTheReleaseSignsChecksumsOffThePool (#46). The private key reaches one
// step of one job, on a GitHub-hosted runner; the draft publishes the
// signature only beside the exact bytes signed; nothing on the pool sees it.
func TestTheReleaseSignsChecksumsOffThePool(t *testing.T) {
	if _, err := os.Stat(filepath.Join("..", "..", ".github", "workflows", "release.yml")); errors.Is(err, fs.ErrNotExist) {
		t.Skipf("release.yml is not in this tree, so the signing is UNCHECKED here: %v", err)
	}
	jobs := workflowJobs(t, "release.yml")
	sign, ok := jobs["sign"]
	if !ok {
		t.Fatal("release.yml has no sign job")
	}
	if got := sign["runs-on"]; got != "ubuntu-latest" {
		t.Errorf("the sign job runs on %v, not ubuntu-latest", got)
	}
	perms, _ := sign["permissions"].(map[string]any)
	for scope, level := range perms {
		if level == "write" {
			t.Errorf("the sign job holds %s: write; it needs none", scope)
		}
	}
	// The secret appears in exactly one step, of this job only: never in a
	// job's or the workflow's own env, which every step would get (#178).
	for _, problem := range signingKeyLeaks(workflowEnv(t, "release.yml"), jobs) {
		t.Error(problem)
	}
	signStep := stepWhere(sign, func(s map[string]any) bool { return s["id"] == "sign" })
	if signStep < 0 {
		t.Fatal("the sign job has no step with id sign")
	}
	run, _ := steps(sign)[signStep]["run"].(string)
	for _, want := range []string{
		`if [ -z "$RELEASE_SIGNING_KEY" ]; then`,
		"umask 077",
		`printf '%s\n' "$RELEASE_SIGNING_KEY" > "$KEY_DIR/key.pem"`,
		`openssl pkeyutl -sign -rawin -inkey "$KEY_DIR/key.pem"`,
		`rm -f "$KEY_DIR/key.pem"`,
		"openssl pkeyutl -verify -rawin -pubin -inkey internal/releasesig/release-key.pem",
		`echo "$SUMS  $WORK/checksums.txt" | sha256sum --check --strict`,
	} {
		if !strings.Contains(run, want) {
			t.Errorf("the signing step does not carry %q", want)
		}
	}
	for _, problem := range printsTheKey(run) {
		t.Error(problem)
	}
	all := steps(sign)
	last := all[len(all)-1]
	clean, _ := last["run"].(string)
	if fmt.Sprint(last["if"]) != "always()" || !strings.Contains(clean, `for d in "$KEY_DIR" "$WORK"; do`) || !strings.Contains(clean, "exit $rc") {
		t.Error("the sign job does not end on an always() step removing the key directory")
	}

	// The draft waits for sign, and attaches the signature only to the bytes signed.
	draft := jobs["draft"]
	needs, _ := draft["needs"].([]any)
	if !slices.Contains(needs, any("sign")) {
		t.Errorf("the draft job does not need sign (%v)", needs)
	}
	attach := stepWhere(draft, runs(`echo "$SIGNED  checksums.txt" | sha256sum --check --strict`))
	sums := stepWhere(draft, runs(`sha256sum --check --strict checksums.txt`))
	switch {
	case attach < 0:
		t.Error("the draft does not check checksums.txt against the hash the sign job signed")
	case sums < 0 || attach < sums:
		t.Error("the draft attaches the signature before it has checked every asset")
	}
}

// TestOnlyTheSignJobHoldsTheKey (#70). RELEASE_SIGNING_KEY is a secret of the
// `release` Environment, which admits release tags only, so a workflow on a
// pushed branch cannot read it:
//
//  1. release.yml's sign job declares `environment: release`;
//  2. no other job of any workflow names the secret;
//  3. a run started by hand must be on the tag it builds, or the Environment
//     refuses the sign job after everything else was built.
func TestOnlyTheSignJobHoldsTheKey(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	sign, ok := jobs["sign"]
	if !ok {
		t.Fatal("release.yml has no sign job")
	}
	env := sign["environment"]
	if m, ok := env.(map[string]any); ok {
		env = m["name"]
	}
	if env != "release" {
		t.Errorf("release.yml's sign job runs in environment %v, not release: its key would be a repository secret any branch can read", sign["environment"])
	}

	files, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Skip(".github/workflows is not in this tree, so where the key is read is UNCHECKED here")
	}
	held := 0
	for _, f := range files {
		name := filepath.Base(f)
		for job, body := range workflowJobs(t, name) {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(raw), "RELEASE_SIGNING_KEY") || !strings.Contains(string(raw), "secrets.") {
				continue
			}
			if name != "release.yml" || job != "sign" {
				t.Errorf("%s's %s job names RELEASE_SIGNING_KEY; only release.yml's sign job, in the release Environment, may", name, job)
				continue
			}
			held++
		}
	}
	if held != 1 {
		t.Errorf("release.yml's sign job does not read RELEASE_SIGNING_KEY (%d jobs do)", held)
	}

	i := stepWhere(jobs["verify"], runs(`[[ "$tag" =~ `))
	if i < 0 {
		t.Fatal(`release.yml's verify job has no tag step`)
	}
	script, _ := steps(jobs["verify"])[i]["run"].(string)
	if !strings.Contains(script, `if [ "$REF" != "refs/tags/$tag" ]; then`) {
		t.Errorf("release.yml's verify job lets a run started by hand build from a branch; the release Environment would refuse its sign job at the end")
	}
}

// TestTheImageIsSignedAndAttested (#715, #739). release.yml's image-sign job
// signs the digest image pushed with cosign, keyless, and attests its build
// provenance, as tools-image.yml does for the tools image. Both read the
// digest image names in its outputs, never a tag. It is a job of its own so
// that the identity token and the attestation write are held by nothing but
// the signer and the attestation: it runs no action but those two, each pinned
// to a commit. imageSigningProblems is the rule, held to a refusal of each part
// below.
func TestTheImageIsSignedAndAttested(t *testing.T) {
	jobs := workflowJobs(t, "release.yml")
	for _, problem := range imageSigningProblems(jobs["image-sign"]) {
		t.Error(problem)
	}
	// The release is drafted only once its image is signed and attested.
	if !slices.Contains(needs(jobs["draft"]), "image-sign") {
		t.Errorf("release.yml's draft job needs %v, not image-sign: a release could be drafted with its image unsigned", needs(jobs["draft"]))
	}
	perms := map[string]any{"packages": "write", "id-token": "write", "attestations": "write"}
	pin := "@" + strings.Repeat("0", 40)
	login := map[string]any{"name": "Log in", "run": `cfg=$(mktemp -d "$RUNNER_TEMP/docker-config.XXXXXX")`}
	installer := map[string]any{"uses": "sigstore/cosign-installer" + pin}
	signRun := `cosign sign --yes --recursive "$DIGEST_REF"`
	sign := map[string]any{"name": "Sign", "run": signRun,
		"env": map[string]any{"DIGEST_REF": "${{ needs.image.outputs.digest-name }}@${{ needs.image.outputs.digest }}"}}
	home := map[string]any{"id": "attest-home", "run": `echo "KT_ATTEST_HOME=$home" >> "$GITHUB_ENV"`}
	attestWith := map[string]any{"subject-name": "${{ needs.image.outputs.digest-name }}",
		"subject-digest": "${{ needs.image.outputs.digest }}", "push-to-registry": true}
	attest := map[string]any{"uses": "actions/attest-build-provenance" + pin,
		"env": map[string]any{"HOME": "${{ steps.attest-home.outputs.home }}"}, "with": attestWith}
	summary := map[string]any{"run": "echo \"cosign verify $REF " + releaseIdentity + "\"\necho \"gh attestation verify oci://$REF " + releaseSigner + "\""}
	cleanup := map[string]any{"if": "always()", "run": `rm -rf "$KT_ATTEST_HOME"`}
	with := func(step map[string]any, key string, value any) map[string]any {
		out := maps.Clone(step)
		out[key] = value
		return out
	}
	without := func(m map[string]any, key string) map[string]any {
		out := maps.Clone(m)
		delete(out, key)
		return out
	}
	needs := []any{"verify", "image"}
	job := func(p map[string]any, s ...any) map[string]any {
		out := map[string]any{"needs": needs, "steps": append(append([]any{login}, s...), summary, cleanup)}
		if p != nil {
			out["permissions"] = p
		}
		return out
	}
	for _, tc := range []struct {
		name    string
		job     map[string]any
		refused bool
	}{
		{"the job as it should be", job(perms, installer, sign, home, attest), false},
		{"no id-token", job(without(perms, "id-token"), installer, sign, home, attest), true},
		{"id-token read", job(with(perms, "id-token", "read"), installer, sign, home, attest), true},
		{"no attestations", job(without(perms, "attestations"), installer, sign, home, attest), true},
		{"no packages", job(without(perms, "packages"), installer, sign, home, attest), true},
		{"no permissions", job(nil, installer, sign, home, attest), true},
		{"not after image", with(job(perms, installer, sign, home, attest), "needs", []any{"verify"}), true},
		{"no cosign installer", job(perms, sign, home, attest), true},
		{"no signing step", job(perms, installer, home, attest), true},
		{"no attestation", job(perms, installer, sign, home), true},
		{"the tag signed", job(perms, installer,
			with(sign, "env", map[string]any{"DIGEST_REF": "${{ needs.image.outputs.ref }}"}), home, attest), true},
		{"the attestation of another digest", job(perms, installer, sign, home,
			with(attest, "with", with(attestWith, "subject-digest", "${{ steps.push.outputs.digest }}"))), true},
		{"the attestation kept off the registry", job(perms, installer, sign, home,
			with(attest, "with", without(attestWith, "push-to-registry"))), true},
		{"cosign before its installer", job(perms, sign, installer, home, attest), true},
		{"the installer on a tag", job(perms, with(installer, "uses", "sigstore/cosign-installer@v4"), sign, home, attest), true},
		{"the attestation on a tag", job(perms, installer, sign, home, with(attest, "uses", "actions/attest-build-provenance@v4")), true},
		{"another action in the job", job(perms, installer, sign, home, attest,
			map[string]any{"uses": "actions/checkout" + pin}), true},
		{"the attestation of another name", job(perms, installer, sign, home,
			with(attest, "with", with(attestWith, "subject-name", "ghcr.io/someone/else"))), true},
		{"the attestation with the runner's own HOME", job(perms, installer, sign, home, without(attest, "env")), true},
		{"no attestation HOME", job(perms, installer, sign, attest), true},
		{"the attestation HOME never removed", with(job(perms, installer, sign, home, attest), "steps",
			[]any{login, installer, sign, home, attest, summary}), true},
		{"the attestation HOME removed only on success", with(job(perms, installer, sign, home, attest), "steps",
			[]any{login, installer, sign, home, attest, summary, without(cleanup, "if")}), true},
		{"DIGEST_REF set again in the step", job(perms, installer,
			with(sign, "run", `DIGEST_REF=$(crane digest ghcr.io/x/kubetower:0.9.1)`+"\n"+signRun), home, attest), true},
		{"DIGEST_REF read in the step", job(perms, installer,
			with(sign, "run", `read -r DIGEST_REF < /tmp/ref`+"\n"+signRun), home, attest), true},
		{"signed without --recursive", job(perms, installer,
			with(sign, "run", strings.Replace(signRun, " --recursive", "", 1)), home, attest), true},
		{"a summary that checks any identity", with(job(perms, installer, sign, home, attest), "steps",
			[]any{login, installer, sign, home, attest, with(summary, "run",
				"echo \"cosign verify $REF --certificate-identity-regexp 'release.yml@refs/tags/' "+releaseSigner+"\""), cleanup}), true},
		{"a summary that checks any workflow's attestation", with(job(perms, installer, sign, home, attest), "steps",
			[]any{login, installer, sign, home, attest, with(summary, "run",
				"echo \"cosign verify $REF "+releaseIdentity+"\"\necho \"gh attestation verify oci://$REF -R $GITHUB_REPOSITORY\""), cleanup}), true},
	} {
		got := imageSigningProblems(tc.job)
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
}

// TestTheImageNamesOnlyTheDigestItPushed (#740). image hands image-sign the
// digest the registry holds, as its outputs, from the step that names it. On
// the first attempt it records that digest as an artifact of the run right
// after the push; a re-run that finds the tag already published reads the
// record back and refuses a tag that now holds another digest, so a label
// somebody set on a replaced image signs nothing. pushedDigestProblems is the
// rule.
func TestTheImageNamesOnlyTheDigestItPushed(t *testing.T) {
	for _, problem := range pushedDigestProblems(workflowJobs(t, "release.yml")["image"]) {
		t.Error(problem)
	}
	outputs := map[string]any{"digest-name": "${{ steps.digest.outputs.name }}", "digest": "${{ steps.digest.outputs.digest }}"}
	absent, published := "steps.probe.outputs.state == 'absent'", "steps.probe.outputs.state == 'published'"
	push := map[string]any{"name": "Push the image that was scanned, then pull it back and ask it", "if": absent, "run": "push"}
	digest := map[string]any{"id": "digest", "run": "inspect"}
	record := map[string]any{"name": "Record the digest this run pushed", "if": absent,
		"env": map[string]any{"DIGEST_REF": "${{ steps.digest.outputs.name }}@${{ steps.digest.outputs.digest }}"},
		"run": `printf '%s\n' "$DIGEST_REF" > "$RUNNER_TEMP/pushed-digest/digest"`}
	upload := map[string]any{"uses": "actions/upload-artifact@x", "if": absent,
		"with": map[string]any{"name": "pushed-image-digest", "path": "${{ runner.temp }}/pushed-digest/digest"}}
	download := map[string]any{"uses": "actions/download-artifact@x", "if": published,
		"with": map[string]any{"name": "pushed-image-digest", "path": "${{ runner.temp }}/pushed-digest"}}
	check := map[string]any{"name": "The tag holds the digest this run pushed", "if": published,
		"env": map[string]any{"DIGEST_REF": "${{ steps.digest.outputs.name }}@${{ steps.digest.outputs.digest }}"},
		"run": "recorded=$(cat \"$RUNNER_TEMP/pushed-digest/digest\")\nif [ \"$recorded\" != \"$DIGEST_REF\" ]; then\n  exit 1\nfi"}
	with := func(step map[string]any, key string, value any) map[string]any {
		out := maps.Clone(step)
		out[key] = value
		return out
	}
	job := func(o map[string]any, s ...any) map[string]any { return map[string]any{"outputs": o, "steps": s} }
	for _, tc := range []struct {
		name    string
		job     map[string]any
		refused bool
	}{
		{"as it should be", job(outputs, push, digest, record, upload, download, check), false},
		{"no outputs", job(nil, push, digest, record, upload, download, check), true},
		{"the tag as the digest", job(with(outputs, "digest", "${{ steps.image.outputs.ref }}"), push, digest, record, upload, download, check), true},
		{"nothing recorded", job(outputs, push, digest, upload, download, check), true},
		{"the record never uploaded", job(outputs, push, digest, record, download, check), true},
		{"recorded before the digest is named", job(outputs, push, record, upload, digest, download, check), true},
		{"recorded on a re-run too", job(outputs, push, digest, with(record, "if", ""), upload, download, check), true},
		{"the record never read back", job(outputs, push, digest, record, upload, check), true},
		{"a re-run that does not compare", job(outputs, push, digest, record, upload, download, with(check, "run", "true")), true},
		{"a re-run that compares the tag", job(outputs, push, digest, record, upload, download,
			with(check, "env", map[string]any{"DIGEST_REF": "${{ steps.image.outputs.ref }}"})), true},
		{"a comparison that does not fail", job(outputs, push, digest, record, upload, download,
			with(check, "run", strings.Replace(check["run"].(string), "exit 1", "echo differs", 1))), true},
		{"the check skipped on a re-run", job(outputs, push, digest, record, upload, download, with(check, "if", absent)), true},
	} {
		got := pushedDigestProblems(tc.job)
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
}

// TestTheReRunComparesTheRecordedDigest (#740). The re-run's comparison is
// run, not read: its script, from release.yml, under bash -eu - an equal
// record passes, a different one and a missing one fail, and the different
// one names a new run rather than a re-run.
func TestTheReRunComparesTheRecordedDigest(t *testing.T) {
	image := workflowJobs(t, "release.yml")["image"]
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash on PATH to run the re-run's comparison with")
	}
	check := stepWhere(image, func(s map[string]any) bool { return s["name"] == "The tag holds the digest this run pushed" })
	if check < 0 {
		t.Fatal("release.yml's image job has no re-run comparison")
	}
	script, _ := steps(image)[check]["run"].(string)
	for _, problem := range recordCheckProblems(t, script) {
		t.Error(problem)
	}
	for name, mutated := range map[string]string{
		"the record overwritten by the tag's digest": strings.Replace(script, `recorded=$(cat "$RUNNER_TEMP/pushed-digest/digest")`,
			`recorded=$(cat "$RUNNER_TEMP/pushed-digest/digest")`+"\n"+`recorded="$DIGEST_REF"`, 1),
		"the comparison inverted": strings.Replace(script, `if [ "$recorded" != "$DIGEST_REF" ]`, `if [ "$recorded" = "$DIGEST_REF" ]`, 1),
		"exit 1 replaced by true": strings.Replace(script, "exit 1", "true", 1),
		"a missing record read as empty": strings.Replace(script, `recorded=$(cat "$RUNNER_TEMP/pushed-digest/digest")`,
			`recorded=$(cat "$RUNNER_TEMP/pushed-digest/digest" 2>/dev/null || true)`+"\n"+`[ -n "$recorded" ] || recorded="$DIGEST_REF"`, 1),
	} {
		if mutated == script {
			t.Fatalf("%s: the comparison is not where this test changes it", name)
		}
		if len(recordCheckProblems(t, mutated)) == 0 {
			t.Errorf("%s: the re-run's comparison is not refused", name)
		}
	}
}

// recordCheckProblems runs script, the re-run's comparison, as release.yml
// would: with the digest the tag holds, the image's ref, and a record equal,
// different or missing.
func recordCheckProblems(t *testing.T, script string) []string {
	t.Helper()
	const held = "ghcr.io/thonicdev/kubetower@sha256:" + "1111111111111111111111111111111111111111111111111111111111111111"
	const other = "ghcr.io/thonicdev/kubetower@sha256:" + "2222222222222222222222222222222222222222222222222222222222222222"
	var problems []string
	for _, tc := range []struct {
		name, record  string
		missing, pass bool
	}{
		{"an equal record", held, false, true},
		{"a different record", other, false, false},
		{"no record", "", true, false},
	} {
		temp := t.TempDir()
		if !tc.missing {
			if err := os.MkdirAll(filepath.Join(temp, "pushed-digest"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(temp, "pushed-digest", "digest"), []byte(tc.record+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("bash", "-eu", "-c", script)
		cmd.Env = append(os.Environ(), "RUNNER_TEMP="+temp, "DIGEST_REF="+held, "REF=ghcr.io/thonicdev/kubetower:0.9.1")
		out, err := cmd.CombinedOutput()
		if passed := err == nil; passed != tc.pass {
			problems = append(problems, fmt.Sprintf("the re-run's comparison with %s: passed=%v, want %v (%s)", tc.name, passed, tc.pass, out))
			continue
		}
		if tc.name == "a different record" && !strings.Contains(string(out), "gh workflow run release --ref 0.9.1 -f tag=0.9.1") {
			problems = append(problems, fmt.Sprintf("the re-run's comparison refuses a different record without naming a new run: %s", out))
		}
	}
	return problems
}

func pushedDigestProblems(job map[string]any) []string {
	var problems []string
	const digestRef = "${{ steps.digest.outputs.name }}@${{ steps.digest.outputs.digest }}"
	outputs, _ := job["outputs"].(map[string]any)
	if outputs["digest-name"] != "${{ steps.digest.outputs.name }}" || outputs["digest"] != "${{ steps.digest.outputs.digest }}" {
		problems = append(problems, fmt.Sprintf("image: its outputs are %v, not the digest step's name and digest", outputs))
	}
	absent, published := "steps.probe.outputs.state == 'absent'", "steps.probe.outputs.state == 'published'"
	at := map[string]int{"push": -1, "digest": -1, "record": -1, "upload": -1, "download": -1, "check": -1}
	for i, step := range steps(job) {
		name, _ := step["name"].(string)
		uses, _ := step["uses"].(string)
		action, _, _ := strings.Cut(uses, "@")
		run, _ := step["run"].(string)
		env, _ := step["env"].(map[string]any)
		with, _ := step["with"].(map[string]any)
		cond := fmt.Sprint(step["if"])
		switch {
		case name == "Push the image that was scanned, then pull it back and ask it":
			at["push"] = i
		case step["id"] == "digest":
			at["digest"] = i
		case name == "Record the digest this run pushed":
			if cond != absent || env["DIGEST_REF"] != digestRef || !strings.Contains(run, `"$DIGEST_REF" > "$RUNNER_TEMP/pushed-digest/digest"`) {
				problems = append(problems, "image: the record step does not write the digest step's digest, on the first attempt only")
				continue
			}
			at["record"] = i
		case action == "actions/upload-artifact":
			if cond != absent || with["name"] != "pushed-image-digest" || with["path"] != "${{ runner.temp }}/pushed-digest/digest" {
				problems = append(problems, "image: the upload is not the recorded digest, on the first attempt only")
				continue
			}
			at["upload"] = i
		case action == "actions/download-artifact":
			if cond != published || with["name"] != "pushed-image-digest" || with["path"] != "${{ runner.temp }}/pushed-digest" {
				problems = append(problems, "image: the download is not the recorded digest, on a re-run only")
				continue
			}
			at["download"] = i
		case name == "The tag holds the digest this run pushed":
			if cond != published || env["DIGEST_REF"] != digestRef ||
				!strings.Contains(run, `recorded=$(cat "$RUNNER_TEMP/pushed-digest/digest")`) ||
				!regexp.MustCompile(`if \[ "\$recorded" != "\$DIGEST_REF" \]; then\n(.*\n)*?\s*exit 1\n`).MatchString(run) {
				problems = append(problems, "image: a re-run does not refuse a tag whose digest is not the recorded one")
				continue
			}
			at["check"] = i
		}
	}
	for _, part := range []string{"push", "digest", "record", "upload", "download", "check"} {
		if at[part] < 0 {
			problems = append(problems, "image: no "+part+" step")
		}
	}
	if len(problems) > 0 {
		return problems
	}
	for _, order := range [][2]string{{"push", "digest"}, {"digest", "record"}, {"record", "upload"}, {"digest", "check"}, {"download", "check"}} {
		if at[order[0]] > at[order[1]] {
			problems = append(problems, fmt.Sprintf("image: the %s step comes after the %s step", order[0], order[1]))
		}
	}
	return problems
}

// TestTheImageRefusesABranchBeforeItPushes (#741, #742). The signature's
// certificate names release.yml at the run's ref, and the published check
// expects the version's tag, so a run on any other ref must push nothing. The
// guard is run, not read: its script, from release.yml, under bash -eu with
// GITHUB_REF and REF set - the tag passes, a branch, another tag and a pull
// request's ref fail, and the error names the remedy. It sits in the image
// job before the registry is asked anything, and so before the push.
func TestTheImageRefusesABranchBeforeItPushes(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash on PATH to run the guard with")
	}
	image := workflowJobs(t, "release.yml")["image"]
	guard := stepWhere(image, func(s map[string]any) bool { return s["name"] == "The run is on the version's tag" })
	probe := stepWhere(image, func(s map[string]any) bool { return s["id"] == "probe" })
	push := stepWhere(image, func(s map[string]any) bool {
		return s["name"] == "Push the image that was scanned, then pull it back and ask it"
	})
	if guard < 0 || probe < 0 || push < 0 {
		t.Fatalf("release.yml's image job lacks the ref guard (%d), the probe (%d) or the push (%d)", guard, probe, push)
	}
	if guard > probe || guard > push {
		t.Errorf("release.yml's image job checks its ref at step %d, after the registry is asked (%d) or pushed to (%d)",
			guard+1, probe+1, push+1)
	}
	step := steps(image)[guard]
	script, _ := step["run"].(string)
	env, _ := step["env"].(map[string]any)
	if env["REF"] != "${{ steps.image.outputs.ref }}" {
		t.Errorf("the ref guard reads REF from %v, not the image's ref", env["REF"])
	}
	for _, problem := range refGuardProblems(script) {
		t.Error(problem)
	}
	inverted := strings.Replace(script, `!= "refs/tags/$tag"`, `= "refs/tags/$tag"`, 1)
	softened := strings.Replace(script, "exit 1", "true", 1)
	if inverted == script || softened == script {
		t.Fatal("the guard's comparison or its exit 1 is not where this test mutates it")
	}
	for name, mutated := range map[string]string{"the comparison inverted": inverted, "exit 1 replaced by true": softened} {
		if len(refGuardProblems(mutated)) == 0 {
			t.Errorf("%s: the ref guard is not refused", name)
		}
	}
}

// refGuardProblems runs script as release.yml would, with GITHUB_REF and REF.
func refGuardProblems(script string) []string {
	var problems []string
	const ref = "ghcr.io/thonicdev/kubetower:0.9.1"
	for _, tc := range []struct {
		githubRef string
		pass      bool
	}{
		{"refs/tags/0.9.1", true},
		{"refs/heads/main", false},
		{"refs/tags/0.9.0", false},
		{"refs/pull/12/merge", false},
	} {
		cmd := exec.Command("bash", "-eu", "-c", script)
		cmd.Env = append(os.Environ(), "GITHUB_REF="+tc.githubRef, "REF="+ref)
		out, err := cmd.CombinedOutput()
		if passed := err == nil; passed != tc.pass {
			problems = append(problems, fmt.Sprintf("the ref guard on %s: passed=%v, want %v (%s)", tc.githubRef, passed, tc.pass, out))
			continue
		}
		if !tc.pass && !strings.Contains(string(out), "gh workflow run release --ref 0.9.1 -f tag=0.9.1") {
			problems = append(problems, fmt.Sprintf("the ref guard on %s does not name the remedy: %s", tc.githubRef, out))
		}
	}
	return problems
}

// releaseIdentity and releaseSigner are what the run summary's verify commands
// name: the certificate's exact identity, this repository's release.yml at the
// ref the run signed from, and the one workflow whose attestation counts.
const (
	releaseIdentity = "--certificate-identity https://github.com/$GITHUB_REPOSITORY/.github/workflows/release.yml@$GITHUB_REF"
	releaseSigner   = "-R $GITHUB_REPOSITORY --signer-workflow $GITHUB_REPOSITORY/.github/workflows/release.yml"
)

// digestRefSet is a shell line that gives DIGEST_REF a value of its own:
// an assignment, an export, a read or a declare.
var digestRefSet = regexp.MustCompile(`(^|[\s;&|(])((export|declare|local|typeset|readonly)(\s+-\S+)*\s+)?DIGEST_REF\+?=|\bread\b[^\n;]*\bDIGEST_REF\b|\bprintf\s+-v\s+DIGEST_REF\b`)

// commitPin is an action's ref when it is a full commit sha.
var commitPin = regexp.MustCompile(`@[0-9a-f]{40}$`)

// The verify commands docs/INSTALL.md publishes name the certificate's exact
// identity, this repository's release.yml at the release tag, and the one
// workflow whose attestation counts: a pattern, or a repository with no
// workflow, accepts a signature or an attestation made anywhere else.
func TestTheDocumentedImageCheckNamesTheReleaseWorkflow(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "INSTALL.md"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("docs/INSTALL.md is not in this tree (the image's build context excludes docs), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range documentedImageCheckProblems(string(raw)) {
		t.Error(problem)
	}
	good := "cosign verify ghcr.io/thonicdev/kubetower:<version> \\\n" +
		"  --certificate-identity https://github.com/thonicdev/kubetower/.github/workflows/release.yml@refs/tags/<version> \\\n" +
		"gh attestation verify oci://ghcr.io/thonicdev/kubetower:<version> -R thonicdev/kubetower \\\n" +
		"  --signer-workflow thonicdev/kubetower/.github/workflows/release.yml\n"
	for _, tc := range []struct {
		name, doc string
		refused   bool
	}{
		{"the check as it should be", good, false},
		{"an identity pattern", strings.Replace(good, "--certificate-identity https://github.com/thonicdev/kubetower/.github/workflows/release.yml@refs/tags/<version>",
			"--certificate-identity-regexp 'release.yml@refs/tags/'", 1), true},
		{"another repository's release.yml", strings.Replace(good, "github.com/thonicdev/kubetower/", "github.com/someone/kubetower/", 1), true},
		{"a branch instead of the tag", strings.Replace(good, "@refs/tags/<version>", "@refs/heads/main", 1), true},
		{"any workflow's attestation", strings.Replace(good, "\\\n  --signer-workflow thonicdev/kubetower/.github/workflows/release.yml", "", 1), true},
		{"no check at all", "", true},
	} {
		if refused := len(documentedImageCheckProblems(tc.doc)) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v", tc.name, refused, tc.refused)
		}
	}
}

func documentedImageCheckProblems(doc string) []string {
	var problems []string
	for _, want := range []string{
		"--certificate-identity https://github.com/thonicdev/kubetower/.github/workflows/release.yml@refs/tags/<version>",
		"--signer-workflow thonicdev/kubetower/.github/workflows/release.yml",
	} {
		if !strings.Contains(doc, want) {
			problems = append(problems, "docs/INSTALL.md does not publish "+want)
		}
	}
	if strings.Contains(doc, "certificate-identity-regexp") {
		problems = append(problems, "docs/INSTALL.md publishes an identity pattern, which a release.yml of any repository matches")
	}
	return problems
}

// imageSigningProblems is what keeps job, release.yml's image job, from
// shipping an image nobody can verify: see TestTheImageIsSignedAndAttested.
func imageSigningProblems(job map[string]any) []string {
	var problems []string
	perms, _ := job["permissions"].(map[string]any)
	for _, scope := range []string{"packages", "id-token", "attestations"} {
		if perms[scope] != "write" {
			problems = append(problems, fmt.Sprintf("image-sign: permissions.%s is %v, want write", scope, perms[scope]))
		}
	}
	if !slices.Contains(needs(job), "image") {
		problems = append(problems, fmt.Sprintf("image-sign: needs %v, not image, whose digest it signs", needs(job)))
	}
	const digestRef = "${{ needs.image.outputs.digest }}"
	const digestName = "${{ needs.image.outputs.digest-name }}"
	at := map[string]int{"installer": -1, "sign": -1, "home": -1, "attest": -1, "summary": -1, "cleanup": -1}
	for i, step := range steps(job) {
		id, _ := step["id"].(string)
		uses, _ := step["uses"].(string)
		action, _, _ := strings.Cut(uses, "@")
		run, _ := step["run"].(string)
		env, _ := step["env"].(map[string]any)
		with, _ := step["with"].(map[string]any)
		cond, _ := step["if"].(string)
		if uses != "" && action != "sigstore/cosign-installer" && action != "actions/attest-build-provenance" {
			problems = append(problems, fmt.Sprintf("image-sign: runs %s; it holds the signing identity, so it runs no action but the installer and the attestation", uses))
			continue
		}
		if uses != "" && !commitPin.MatchString(uses) {
			problems = append(problems, fmt.Sprintf("image-sign: %s is not pinned to a commit", uses))
			continue
		}
		switch {
		case action == "sigstore/cosign-installer":
			at["installer"] = i
		case strings.Contains(run, "cosign sign"):
			ref, _ := env["DIGEST_REF"].(string)
			if !strings.Contains(run, `"$DIGEST_REF"`) || ref != digestName+"@"+digestRef {
				problems = append(problems, fmt.Sprintf("image-sign: cosign signs %q, not the digest image pushed (%s)", ref, digestRef))
				continue
			}
			if !strings.Contains(run, "--recursive") {
				problems = append(problems, "image-sign: cosign sign has no --recursive, so an index's platforms go unsigned")
				continue
			}
			if digestRefSet.MatchString(run) {
				problems = append(problems, "image-sign: the signing step sets DIGEST_REF itself, so it may sign something other than image's digest")
				continue
			}
			at["sign"] = i
		case id == "attest-home":
			at["home"] = i
		case action == "actions/attest-build-provenance":
			if with["subject-digest"] != digestRef || with["subject-name"] != digestName || with["push-to-registry"] != true {
				problems = append(problems, fmt.Sprintf("image-sign: the attestation is of %v@%v with push-to-registry %v, want %s@%s pushed to the registry",
					with["subject-name"], with["subject-digest"], with["push-to-registry"], digestName, digestRef))
				continue
			}
			if env["HOME"] != "${{ steps.attest-home.outputs.home }}" {
				problems = append(problems, fmt.Sprintf("image-sign: the attestation runs with HOME %v, not the job's own attest-home", env["HOME"]))
				continue
			}
			at["attest"] = i
		case strings.Contains(run, "cosign verify"):
			if !strings.Contains(run, releaseIdentity) || strings.Contains(run, "identity-regexp") || !strings.Contains(run, releaseSigner) {
				problems = append(problems, "image-sign: the summary's verify commands do not name this repository's release.yml exactly")
				continue
			}
			at["summary"] = i
		case strings.Contains(run, `rm -rf "$KT_ATTEST_HOME"`) && cond == "always()":
			at["cleanup"] = i
		}
	}
	for _, part := range []string{"installer", "sign", "home", "attest", "summary", "cleanup"} {
		if at[part] < 0 {
			problems = append(problems, "image-sign: no "+part+" step")
		}
	}
	if len(problems) > 0 {
		return problems
	}
	for _, order := range [][2]string{{"installer", "sign"}, {"home", "attest"}, {"attest", "cleanup"}} {
		if at[order[0]] > at[order[1]] {
			problems = append(problems, fmt.Sprintf("image-sign: the %s step comes after the %s step", order[0], order[1]))
		}
	}
	return problems
}

// TestTheImageWaitsForTheReleaseApproval (#492). release.yml's image job is
// the one push a re-run cannot take back, so it needs sign, whose release
// Environment asks a person to approve: the registry receives nothing before
// the release is approved. The release takes one approval, so image is not an
// Environment job itself - one would ask for a second. Nor does it carry a
// job-level if: needs waits for sign only through the default success(), and
// an always(), !cancelled() or failure() would let the image push after a
// refused or failed sign. Any if is refused, however it is spelt. Nor does
// sign or image carry a job-level continue-on-error, whatever its value: on
// sign it would let a failed signature count as a success and the image push
// unsigned; on image, a failed push would read green. The same holds for
// every step of both jobs: a step-level continue-on-error, or an if: false on
// the signing step, lets sign succeed with no signature and image push. So no
// step of either job carries continue-on-error, and none carries an if unless
// stepConditions allows that step that exact if. sign keeps its signing step,
// id sign.
// imageApprovalProblems is the rule, held to a refusal of each part below.
func TestTheImageWaitsForTheReleaseApproval(t *testing.T) {
	for _, problem := range imageApprovalProblems(workflowJobs(t, "release.yml")) {
		t.Error(problem)
	}
	for _, tc := range []struct {
		name    string
		image   map[string]any
		refused bool
	}{
		{"needs sign", map[string]any{"needs": []any{"verify", "sign"}}, false},
		{"needs sign alone, as a string", map[string]any{"needs": "sign"}, false},
		{"no needs", map[string]any{}, true},
		{"needs without sign", map[string]any{"needs": []any{"verify", "archives"}}, true},
		{"environment release, a second approval", map[string]any{"environment": "release", "needs": []any{"sign"}}, true},
		{"environment release as a mapping", map[string]any{"environment": map[string]any{"name": "release"}, "needs": []any{"sign"}}, true},
		{"if always()", map[string]any{"needs": []any{"sign"}, "if": "always()"}, true},
		{"if ${{ !cancelled() }}", map[string]any{"needs": []any{"sign"}, "if": "${{ !cancelled() }}"}, true},
		{"if failure()", map[string]any{"needs": []any{"sign"}, "if": "failure()"}, true},
		{"if success(), still refused", map[string]any{"needs": []any{"sign"}, "if": "success()"}, true},
		{"if as an empty string", map[string]any{"needs": []any{"sign"}, "if": ""}, true},
		{"image continue-on-error true", map[string]any{"needs": []any{"sign"}, "continue-on-error": true}, true},
		{"image continue-on-error ${{ true }}", map[string]any{"needs": []any{"sign"}, "continue-on-error": "${{ true }}"}, true},
		{"image continue-on-error as an expression", map[string]any{"needs": []any{"sign"}, "continue-on-error": "${{ github.event_name == 'workflow_dispatch' }}"}, true},
		{"image continue-on-error false, still refused", map[string]any{"needs": []any{"sign"}, "continue-on-error": false}, true},
	} {
		got := imageApprovalProblems(map[string]map[string]any{"image": tc.image, "sign": withSigningStep(nil)})
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
	image := map[string]any{"needs": []any{"sign"}}
	for _, tc := range []struct {
		name    string
		sign    map[string]any
		refused bool
	}{
		{"sign without continue-on-error", map[string]any{"environment": "release"}, false},
		{"sign continue-on-error true", map[string]any{"continue-on-error": true}, true},
		{"sign continue-on-error ${{ true }}", map[string]any{"continue-on-error": "${{ true }}"}, true},
		{"sign continue-on-error as an expression", map[string]any{"continue-on-error": "${{ github.event_name == 'workflow_dispatch' }}"}, true},
		{"sign continue-on-error false, still refused", map[string]any{"continue-on-error": false}, true},
		{"sign with a job-level if", map[string]any{"if": "always()"}, true},
	} {
		got := imageApprovalProblems(map[string]map[string]any{"image": image, "sign": withSigningStep(tc.sign)})
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
	// Steps. signing is sign's signing step; cleanup and build are steps
	// stepConditions allows an if, each its own one.
	signing := map[string]any{"id": "sign", "name": "Sign checksums.txt", "run": "sign"}
	cleanup := map[string]any{"name": "Remove the key", "if": "always()", "run": "rm"}
	build := map[string]any{"uses": "docker/build-push-action@0000", "if": "steps.probe.outputs.state == 'absent'"}
	with := func(step map[string]any, key string, value any) map[string]any {
		out := maps.Clone(step)
		out[key] = value
		return out
	}
	for _, tc := range []struct {
		name        string
		sign, image []any
		refused     bool
	}{
		{"the allowed steps, each with its own if", []any{signing, cleanup}, []any{build}, false},
		{"the signing step with continue-on-error: true", []any{with(signing, "continue-on-error", true), cleanup}, nil, true},
		{"the signing step with continue-on-error: false, still refused", []any{with(signing, "continue-on-error", false)}, nil, true},
		{"the signing step with if: false", []any{with(signing, "if", false), cleanup}, nil, true},
		{"the signing step with if: ${{ always() }}", []any{with(signing, "if", "${{ always() }}")}, nil, true},
		{"the signing step missing", []any{cleanup}, nil, true},
		{"the signing step under another id", []any{with(signing, "id", "signed")}, nil, true},
		{"an image step with if: ${{ always() }}", []any{signing}, []any{map[string]any{"name": "Push", "if": "${{ always() }}"}}, true},
		{"an image step with continue-on-error: true", []any{signing}, []any{map[string]any{"name": "Push", "continue-on-error": true}}, true},
		{"an allowed step with another if", []any{signing, with(cleanup, "if", "${{ always() }}")}, nil, true},
		{"an allowed build step with if: false", []any{signing}, []any{with(build, "if", false)}, true},
		{"an allowed sign step's if on an image step of the same name", []any{signing}, []any{map[string]any{"name": "Remove the key", "if": "always()"}}, true},
		{"the scan step named like the build step, with its if", []any{signing}, []any{map[string]any{
			"name": "docker/build-push-action", "uses": "aquasecurity/trivy-action@0000",
			"if": "steps.probe.outputs.state == 'absent'"}}, true},
		{"the build step given a name, keeping its if", []any{signing}, []any{with(build, "name", "Build")}, true},
		// A named allowed step is keyed on its action too: the scan named like
		// the push, with the push's if, would skip on a re-run.
		{"the scan step named like the push step, with its if", []any{signing}, []any{map[string]any{
			"name": "Push the image that was scanned, then pull it back and ask it", "uses": "aquasecurity/trivy-action@0000",
			"if": "steps.probe.outputs.state == 'absent'"}}, true},
		{"the push step, named, with no action, keeping its if", []any{signing}, []any{map[string]any{
			"name": "Push the image that was scanned, then pull it back and ask it", "run": "push",
			"if": "steps.probe.outputs.state == 'absent'"}}, false},
		{"two steps of one job with one label", []any{signing}, []any{build, build}, true},
		{"two steps of one job with one name", []any{signing, cleanup, cleanup}, nil, true},
	} {
		got := imageApprovalProblems(map[string]map[string]any{
			"sign":  {"steps": tc.sign},
			"image": {"needs": []any{"sign"}, "steps": tc.image},
		})
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
	// Two run steps with neither a name nor an action are refused, with a
	// message saying so rather than naming a label they do not have.
	unnamed := imageApprovalProblems(map[string]map[string]any{
		"sign":  {"steps": []any{signing}},
		"image": {"needs": []any{"sign"}, "steps": []any{map[string]any{"run": "a"}, map[string]any{"run": "b"}}},
	})
	if len(unnamed) != 1 || !strings.Contains(unnamed[0], "neither a name nor an action") {
		t.Errorf("two unnamed run steps: %v, want one problem saying they have neither a name nor an action", unnamed)
	}
	if got := imageApprovalProblems(map[string]map[string]any{}); len(got) == 0 {
		t.Error("a release.yml without an image job is not refused")
	}
}

// imageApprovalProblems is what is wrong with release.yml's image job against
// TestTheImageWaitsForTheReleaseApproval.
func imageApprovalProblems(jobs map[string]map[string]any) []string {
	image, ok := jobs["image"]
	if !ok {
		return []string{"release.yml has no image job"}
	}
	var out []string
	env := image["environment"]
	if m, ok := env.(map[string]any); ok {
		env = m["name"]
	}
	if env == "release" {
		out = append(out, "release.yml's image job runs in the release environment: the release would ask for a "+
			"second approval. sign's is the one; image waits for it through needs: sign")
	}
	if !slices.Contains(needs(image), "sign") {
		out = append(out, fmt.Sprintf("release.yml's image job does not need sign (%v): it would push before the "+
			"release is approved", needs(image)))
	}
	if cond, ok := image["if"]; ok {
		out = append(out, fmt.Sprintf("release.yml's image job has a job-level if (%q): it waits for sign's "+
			"approval only through the default success(), and an if may run it after a refused sign - remove it",
			fmt.Sprint(cond)))
	}
	if cond, ok := jobs["sign"]["if"]; ok {
		out = append(out, fmt.Sprintf("release.yml's sign job has a job-level if (%q): it would let the job skip "+
			"or run after a failure - remove it", fmt.Sprint(cond)))
	}
	for _, name := range []string{"sign", "image", "image-sign"} {
		if v, ok := jobs[name]["continue-on-error"]; ok {
			out = append(out, fmt.Sprintf("release.yml's %s job has a job-level continue-on-error (%v): a failed "+
				"sign would let the image push unsigned, a failed image would read green - remove it", name, v))
		}
		seen := map[string]int{}
		for i, step := range steps(jobs[name]) {
			label := stepLabel(step)
			where := fmt.Sprintf("release.yml's %s job's step %d (%s)", name, i+1, label)
			if label == "" {
				where = fmt.Sprintf("release.yml's %s job's step %d (no name, no action)", name, i+1)
			}
			if first, dup := seen[label]; dup && label == "" {
				out = append(out, fmt.Sprintf("%s is, like step %d, a step with neither a name nor an action: "+
					"the two cannot be told apart - give each a name", where, first))
			} else if dup {
				out = append(out, fmt.Sprintf("%s has the label of step %d: two steps of one job may not share a "+
					"name, or an action when they have none, or one could pass for the other - name them apart",
					where, first))
			} else {
				seen[label] = i + 1
			}
			if v, ok := step["continue-on-error"]; ok {
				out = append(out, fmt.Sprintf("%s has continue-on-error (%v): a failure there would read as a "+
					"success - remove it", where, v))
			}
			cond, has := step["if"]
			allowed, listed := stepConditions[conditionKeyOf(name, step)]
			switch {
			case has && !listed:
				out = append(out, fmt.Sprintf("%s has an if (%v): no step of sign or image may skip itself or run "+
					"after a failure unless stepConditions allows it - remove it", where, cond))
			case has && listed && fmt.Sprint(cond) != allowed:
				out = append(out, fmt.Sprintf("%s has the if %v, not the one stepConditions allows it (%s)",
					where, cond, allowed))
			}
		}
	}
	signed := false
	for _, step := range steps(jobs["sign"]) {
		if step["id"] == "sign" {
			signed = true
		}
	}
	if !signed {
		out = append(out, "release.yml's sign job has no step with id sign: nothing signs checksums.txt, and the "+
			"draft's signature would be empty")
	}
	return out
}

// stepConditions are the steps of release.yml's sign and image jobs allowed a
// step-level if, keyed by job, step name and action together (conditionKeyOf), each
// with the one if it may carry. The name alone would let any step renamed like
// an allowed one borrow its if: the scan named like the build step would skip
// on a re-run.
var stepConditions = map[conditionKey]string{
	// The clean-ups run whatever happened: they remove the key, the registry
	// credential and the image from the runner.
	{"sign", "Remove the key", ""}:                       "always()",
	{"image", "Remove the credential and the image", ""}: "always()",
	// The build and push are skipped when the version tag is already in the
	// registry (a re-run after the push): the job then scans the registry copy.
	{"image", "", "docker/setup-buildx-action"}:                                    "steps.probe.outputs.state == 'absent'",
	{"image", "", "docker/build-push-action"}:                                      "steps.probe.outputs.state == 'absent'",
	{"image", "Push the image that was scanned, then pull it back and ask it", ""}: "steps.probe.outputs.state == 'absent'",
	// The first attempt records the digest it pushed; a re-run reads that
	// record back and checks the tag still holds it (#740).
	{"image", "Record the digest this run pushed", ""}:        "steps.probe.outputs.state == 'absent'",
	{"image", "", "actions/upload-artifact"}:                  "steps.probe.outputs.state == 'absent'",
	{"image", "", "actions/download-artifact"}:                "steps.probe.outputs.state == 'published'",
	{"image", "The tag holds the digest this run pushed", ""}: "steps.probe.outputs.state == 'published'",
	{"image-sign", "Remove the credential", ""}:               "always()",
}

// conditionKey is a step of a job as stepConditions knows it: its name and the
// action it uses without the ref, either of which may be empty.
type conditionKey struct{ job, name, action string }

// conditionKeyOf is step's conditionKey in job.
func conditionKeyOf(job string, step map[string]any) conditionKey {
	name, _ := step["name"].(string)
	uses, _ := step["uses"].(string)
	action, _, _ := strings.Cut(uses, "@")
	return conditionKey{job, name, action}
}

// stepLabel names a step: its name, or the action it uses without the ref.
func stepLabel(step map[string]any) string {
	if name, ok := step["name"].(string); ok && name != "" {
		return name
	}
	uses, _ := step["uses"].(string)
	action, _, _ := strings.Cut(uses, "@")
	return action
}

// withSigningStep is job with sign's signing step added, for the cases that
// test something else.
func withSigningStep(job map[string]any) map[string]any {
	out := maps.Clone(job)
	if out == nil {
		out = map[string]any{}
	}
	out["steps"] = []any{map[string]any{"id": "sign", "name": "Sign checksums.txt"}}
	return out
}

// githubPathMatch reads a workflow's `paths` filter as GitHub does: each
// pattern in order, a `!` one excluding, the last that matches deciding; `*`
// stops at `/`, `**` does not, and `**/` may match nothing.
func githubPathMatch(t *testing.T, patterns []any, file string) bool {
	t.Helper()
	run := false
	for _, p := range patterns {
		pat := fmt.Sprint(p)
		negate := strings.HasPrefix(pat, "!")
		pat = strings.TrimPrefix(pat, "!")
		var re strings.Builder
		re.WriteString("^")
		for i := 0; i < len(pat); i++ {
			switch {
			case strings.HasPrefix(pat[i:], "**/"):
				re.WriteString("(?:.*/)?")
				i += 2
			case strings.HasPrefix(pat[i:], "**"):
				re.WriteString(".*")
				i++
			case pat[i] == '*':
				re.WriteString("[^/]*")
			case pat[i] == '?':
				re.WriteString("[^/]")
			default:
				re.WriteString(regexp.QuoteMeta(pat[i : i+1]))
			}
		}
		re.WriteString("$")
		if regexp.MustCompile(re.String()).MatchString(file) {
			run = !negate
		}
	}
	return run
}

// TestACHANGELOGChangeRunsCI (#98). The front end reads CHANGELOG.md at build
// time for What's new, so a pull request or a push to main changing it alone
// must run ci.yml - its front-end build and tests - and security.yml, whose run
// release.yml's verify asks for on the tagged commit, while other Markdown,
// LICENSE and .gitignore alone still do not.
func TestACHANGELOGChangeRunsCI(t *testing.T) {
	for _, workflow := range []string{"ci.yml", "security.yml"} {
		t.Run(workflow, func(t *testing.T) { changelogStarts(t, workflow) })
	}
}

func changelogStarts(t *testing.T, workflow string) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", workflow))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("%s is not in this tree, so what starts it is UNCHECKED here: %v", workflow, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	on, _ := doc["on"].(map[string]any)
	if on == nil {
		on, _ = doc["true"].(map[string]any)
	}
	for _, event := range []string{"pull_request", "push"} {
		trigger, _ := on[event].(map[string]any)
		if trigger == nil {
			t.Errorf("%s has no %s trigger", workflow, event)
			continue
		}
		if _, ok := trigger["paths-ignore"]; ok {
			t.Errorf("%s's %s trigger has paths-ignore, which cannot let CHANGELOG.md back in", workflow, event)
		}
		patterns, _ := trigger["paths"].([]any)
		if len(patterns) == 0 {
			t.Errorf("%s's %s trigger has no paths filter", workflow, event)
			continue
		}
		for file, want := range map[string]bool{
			"CHANGELOG.md":                     true,
			"web/ui/src/whatsnew/changelog.ts": true,
			"internal/web/server.go":           true,
			".github/workflows/ci.yml":         true,
			"README.md":                        false,
			"docs/EXTRAS.md":                   false,
			"web/ui/README.md":                 false,
			"LICENSE":                          false,
			".gitignore":                       false,
			"docs/CHANGELOG.md":                false,
		} {
			if got := githubPathMatch(t, patterns, file); got != want {
				t.Errorf("%s's %s trigger %v on a change to %s alone runs: %v, want %v", workflow, event, patterns, file, got, want)
			}
		}
	}
}

// The release notes point at the signing key at this release's tag, as their
// text says: unsigned.md names the tag @TAG@, never main, and the draft job
// puts the tag in once it has read the file and before it uses it (#100).
func TestTheReleaseNotesLinkTheKeyAtTheTag(t *testing.T) {
	notes, err := os.ReadFile(filepath.Join("..", "..", "packaging", "release-notes", "unsigned.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(notes), "https://github.com/thonicdev/kubetower/blob/@TAG@/internal/releasesig/release-key.pem") {
		t.Error("unsigned.md does not link release-key.pem at @TAG@")
	}
	if strings.Contains(string(notes), "/blob/main/") {
		t.Error("unsigned.md links a file on main, not at the release's tag")
	}
	run := jobText(workflowJobs(t, "release.yml")["draft"])
	read := strings.Index(run, `"repos/$REPO/contents/packaging/release-notes/unsigned.md?ref=$TAG" >"$notes"`)
	put := strings.Index(run, `sed -i "s/@TAG@/$TAG/g" "$notes"`)
	used := strings.Index(run, `gh release view "$TAG"`)
	if read < 0 || put < 0 || used < 0 || !(read < put && put < used) {
		t.Errorf("the draft job does not put the tag into the notes between reading and using them (read %d, sed %d, use %d)", read, put, used)
	}
}

// workflowEnv is a workflow's top-level env, or nil.
func workflowEnv(t *testing.T, file string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", file))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Env map[string]any `json:"env"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return doc.Env
}

// signingKeyLeaks are the places release.yml hands RELEASE_SIGNING_KEY out
// beyond the sign job's signing step (#46, #178): the workflow's env, a job's
// env (every step of the job would get it), or another step.
func signingKeyLeaks(workflow map[string]any, jobs map[string]map[string]any) []string {
	var out []string
	names := func(env map[string]any) bool { return strings.Contains(fmt.Sprint(env), "RELEASE_SIGNING_KEY") }
	if names(workflow) {
		out = append(out, "release.yml's workflow-level env names RELEASE_SIGNING_KEY: every job would get it")
	}
	for name, job := range jobs {
		if env, _ := job["env"].(map[string]any); names(env) {
			out = append(out, fmt.Sprintf("release.yml's %s job env names RELEASE_SIGNING_KEY: every step of it would get it", name))
		}
		for _, step := range steps(job) {
			env, _ := step["env"].(map[string]any)
			text := jobText(map[string]any{"steps": []any{step}})
			has := strings.Contains(text, "secrets.RELEASE_SIGNING_KEY")
			if has && (name != "sign" || step["id"] != "sign") {
				out = append(out, fmt.Sprintf("release.yml's %s job step %q reads RELEASE_SIGNING_KEY; only sign's signing step may", name, step["name"]))
			}
			if name == "sign" && step["id"] == "sign" && env["RELEASE_SIGNING_KEY"] != "${{ secrets.RELEASE_SIGNING_KEY }}" {
				out = append(out, fmt.Sprintf("the signing step does not take the key from its env (%v)", env["RELEASE_SIGNING_KEY"]))
			}
		}
	}
	sort.Strings(out)
	return out
}

// keyPrinters are what in a script can put the key on the log, unmasked:
// tracing, echoing it quoted or not, encoding it (a masked secret encoded is
// no longer masked), or printing the file it was written to (#178).
var keyPrinters = []struct {
	pattern *regexp.Regexp
	what    string
}{
	{regexp.MustCompile(`(?m)\bset\s+-[a-z]*x`), "tracing (set -x)"},
	{regexp.MustCompile(`\becho\b[^\n|;&]*\$\{?RELEASE_SIGNING_KEY`), "echo of the key"},
	{regexp.MustCompile(`\$\{?RELEASE_SIGNING_KEY[^\n]*\|\s*(base64|xxd|od|hexdump)`), "the key piped to an encoder"},
	{regexp.MustCompile(`\b(base64|xxd|od|hexdump)\b[^\n]*\$\{?RELEASE_SIGNING_KEY`), "an encoder given the key"},
	{regexp.MustCompile(`\bcat\s+"?\$KEY_DIR`), "cat of the key file"},
}

// printsTheKey is what in the signing step's script could print the key.
func printsTheKey(run string) []string {
	var out []string
	for _, p := range keyPrinters {
		if p.pattern.MatchString(run) {
			out = append(out, "the signing step carries "+p.what+", which can print the key")
		}
	}
	return out
}

// The key-leak checks see what they were missing (#178): a job's or
// the workflow's env, an unquoted echo and an encoder. The release workflow
// itself, as committed, trips none (TestTheReleaseSignsChecksumsOffThePool).
func TestTheKeyLeakChecksSeeEveryWay(t *testing.T) {
	signStep := map[string]any{"id": "sign", "name": "Sign", "env": map[string]any{"RELEASE_SIGNING_KEY": "${{ secrets.RELEASE_SIGNING_KEY }}"},
		"run": `printf '%s\n' "$RELEASE_SIGNING_KEY" > "$KEY_DIR/key.pem"`}
	clean := map[string]map[string]any{"sign": {"steps": []any{signStep}}, "build": {"steps": []any{map[string]any{"name": "Build", "run": "make"}}}}
	if got := signingKeyLeaks(nil, clean); len(got) != 0 {
		t.Fatalf("a clean workflow: %v", got)
	}
	secret := map[string]any{"RELEASE_SIGNING_KEY": "${{ secrets.RELEASE_SIGNING_KEY }}"}
	if got := signingKeyLeaks(secret, clean); len(got) != 1 || !strings.Contains(got[0], "workflow-level") {
		t.Errorf("a workflow-level env: %v", got)
	}
	jobEnv := map[string]map[string]any{"sign": {"env": secret, "steps": []any{signStep}}}
	if got := signingKeyLeaks(nil, jobEnv); len(got) != 1 || !strings.Contains(got[0], "sign job env") {
		t.Errorf("a job-level env: %v", got)
	}
	for _, run := range []string{
		"echo $RELEASE_SIGNING_KEY",
		`echo "${RELEASE_SIGNING_KEY}" > /dev/stderr`,
		`printf '%s' "$RELEASE_SIGNING_KEY" | base64`,
		`base64 <<< "$RELEASE_SIGNING_KEY"`,
		"set -euxo pipefail",
		`cat "$KEY_DIR/key.pem"`,
	} {
		if len(printsTheKey(run)) == 0 {
			t.Errorf("%q passes", run)
		}
	}
	for _, run := range []string{`printf '%s\n' "$RELEASE_SIGNING_KEY" > "$KEY_DIR/key.pem"`, `if [ -z "$RELEASE_SIGNING_KEY" ]; then`, "set -euo pipefail"} {
		if got := printsTheKey(run); len(got) != 0 {
			t.Errorf("%q is refused: %v", run, got)
		}
	}
}

// TestTheToolsImageCheckNamesAreTheRunsOwn: ownNames lets tools-image.yml's
// check job remove "$TOOLS_IMAGE" and "$TOOLS_CONTAINER" because no other run
// shares them; this holds that, in the job's env, each carries the run id, the
// attempt and the matrix index, so a later fixed value is refused.
func TestTheToolsImageCheckNamesAreTheRunsOwn(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "tools-image.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("tools-image.yml is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if problems := toolsCheckNameProblems(raw); len(problems) > 0 {
		t.Error(strings.Join(problems, "\n"))
	}
	for _, mutated := range []string{
		strings.Replace(string(raw), "TOOLS_IMAGE: kubetower-tools:check-${{ github.run_id }}-${{ github.run_attempt }}-${{ strategy.job-index }}", "TOOLS_IMAGE: kubetower-tools:check", 1),
		strings.Replace(string(raw), "TOOLS_CONTAINER: kt-tools-check-${{ github.run_id }}-${{ github.run_attempt }}-${{ strategy.job-index }}", "TOOLS_CONTAINER: kt-tools-check-${{ github.run_id }}", 1),
	} {
		if mutated == string(raw) {
			t.Fatal("the mutation was not applied")
		}
		if len(toolsCheckNameProblems([]byte(mutated))) == 0 {
			t.Error("a name no longer the run's own was not refused")
		}
	}
}

func toolsCheckNameProblems(raw []byte) []string {
	var doc struct {
		Jobs map[string]map[string]any `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return []string{err.Error()}
	}
	env, _ := doc.Jobs["check"]["env"].(map[string]any)
	var out []string
	for _, name := range []string{"TOOLS_IMAGE", "TOOLS_CONTAINER"} {
		v, _ := env[name].(string)
		for _, part := range []string{"${{ github.run_id }}", "${{ github.run_attempt }}", "${{ strategy.job-index }}"} {
			if !strings.Contains(v, part) {
				out = append(out, fmt.Sprintf("tools-image.yml check: %s = %q does not carry %s", name, v, part))
			}
		}
	}
	return out
}

// TestTheWindowsUpdateJobHoldsNothingAndFailsLoud. ci.yml's windows-update
// job runs off the pool, on a GitHub-hosted Windows runner (offPool, #477),
// and installs software there. What makes that acceptable, and what makes its
// green mean something, is read here rather than trusted to a comment:
//
//   - it holds nothing: no permissions of its own (so the workflow's
//     `contents: read`), and no secret anywhere in the job;
//   - a failure fails it: no continue-on-error on the job or a step, and no
//     step that an `if:` could skip;
//   - the old release is trusted only as far as the release key: the signature
//     of checksums.txt is verified with internal/releasesig's public key, and
//     the setup against checksums.txt;
//   - the replay asks for every case, the short-name one included, and passes
//     the script's exit code on;
//   - the checkout leaves no token in .git/config while the installers run.
//
// The steps are read as data, not searched for text: a switch turned off with
// `:$false`, an `exit 0` beside the exit-code line or a `|| true` after a check
// all contain the text a substring match looks for.
func TestTheWindowsUpdateJobHoldsNothingAndFailsLoud(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("ci.yml is not in this tree, so the windows-update job is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Permissions any                       `json:"permissions"`
		Jobs        map[string]map[string]any `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, problem := range windowsUpdateProblems(doc.Permissions, doc.Jobs["windows-update"]) {
		t.Error(problem)
	}
}

// windowsUpdateProblems is what is wrong with the windows-update job, given
// the workflow's permissions; TestTheWindowsUpdateRuleRefusesEachBreak holds it
// to the ways the job could go wrong.
func windowsUpdateProblems(workflowPerms any, job map[string]any) []string {
	if job == nil {
		return []string{"ci.yml has no windows-update job"}
	}
	var problems []string
	if perms, ok := workflowPerms.(map[string]any); !ok || len(perms) != 1 || perms["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("ci.yml's permissions are %v, not {contents: read}: "+
			"the windows-update job, off the pool, inherits them", workflowPerms))
	}
	if p, ok := job["permissions"]; ok {
		problems = append(problems, fmt.Sprintf("the windows-update job sets permissions %v: it needs none "+
			"beyond the workflow's contents: read", p))
	}
	whole, err := json.Marshal(job)
	if err != nil {
		return append(problems, err.Error())
	}
	if secretsContext.Match(whole) {
		problems = append(problems, "the windows-update job reads a secret: it runs off the pool, and holds none")
	}
	if _, ok := job["continue-on-error"]; ok {
		problems = append(problems, "the windows-update job has continue-on-error: a failed replay would read as green")
	}
	if _, ok := job["timeout-minutes"]; !ok {
		problems = append(problems, "the windows-update job has no timeout-minutes")
	}
	steps, _ := job["steps"].([]any)
	defaults, _ := job["defaults"].(map[string]any)
	defaultRun, _ := defaults["run"].(map[string]any)
	replays, verify := 0, false
	for i, s := range steps {
		step, _ := s.(map[string]any)
		where := fmt.Sprintf("the windows-update job's step %d (%v)", i+1, step["name"])
		if uses, _ := step["uses"].(string); strings.HasPrefix(uses, "actions/checkout@") {
			with, _ := step["with"].(map[string]any)
			if v := fmt.Sprint(with["persist-credentials"]); v != "false" {
				problems = append(problems, where+" checks out with persist-credentials "+v+", not false: the token "+
					"would stay in .git/config while the installers run")
			}
		}
		if _, ok := step["continue-on-error"]; ok {
			problems = append(problems, where+" has continue-on-error: a failure there would read as green")
		}
		if _, ok := step["if"]; ok {
			problems = append(problems, where+" has an if: every step runs, or the job proves less than it says")
		}
		run, _ := step["run"].(string)
		if strings.Contains(run, "openssl pkeyutl -verify -rawin -pubin -inkey internal/releasesig/release-key.pem") &&
			strings.Contains(run, `-sigfile "$d/checksums.txt.sig"`) &&
			strings.Contains(run, "sha256sum --check --strict") &&
			strings.Contains(run, "set -euo pipefail") && step["shell"] == "bash" {
			verify = true
			// Each check is a command of its own, whose status is the step's:
			// openssl alone, sha256sum last in its pipe, neither negated nor
			// under an if, and -e never turned off.
			openssl := regexp.MustCompile(`^openssl pkeyutl -verify [^;|&#!]*$`)
			sum := regexp.MustCompile(`^[^;|&#!]*\| sha256sum --check --strict$`)
			for _, command := range shellCommands(run) {
				switch {
				case strings.Contains(command, "openssl pkeyutl -verify") && !openssl.MatchString(command),
					strings.Contains(command, "sha256sum --check") && !sum.MatchString(command):
					problems = append(problems, fmt.Sprintf("%s runs a check as part of a longer command (%q): "+
						"its failure would not fail the step", where, command))
				case regexp.MustCompile(`^set\s+\+[eo]`).MatchString(command):
					problems = append(problems, fmt.Sprintf("%s turns errexit or pipefail off (%q)", where, command))
				}
			}
		}
		if strings.Contains(run, "test-update.ps1") {
			replays++
			shell := step["shell"]
			if shell == nil {
				shell = defaultRun["shell"]
			}
			for _, p := range replayProblems(shell, run) {
				problems = append(problems, where+" "+p)
			}
		}
	}
	if !verify {
		problems = append(problems, "no step of the windows-update job verifies checksums.txt.sig with "+
			"internal/releasesig/release-key.pem and the old setup against checksums.txt, in bash with set -euo pipefail")
	}
	if replays == 0 {
		problems = append(problems, "no step of the windows-update job runs packaging/windows/test-update.ps1")
	}
	return problems
}

// TestTheGoWindowsJobHoldsNothingAndRunsRealTests. ci.yml's go-windows job
// runs off the pool, on a GitHub-hosted Windows runner (offPool), the tests
// whose answer depends on Windows (#558, #564, #781). It holds nothing, a
// failure fails it, and every test it names is a test of its package: a name
// that matches no function would pass as a run of no test. The step itself
// fails on any named test that did not print its PASS line, which is held by
// running its script (goWindowsStub).
func TestTheGoWindowsJobHoldsNothingAndRunsRealTests(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("ci.yml is not in this tree, so the go-windows job is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Env  map[string]any            `json:"env"`
		Jobs map[string]map[string]any `json:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// What the workflow sets for every job reaches this one too.
	if raw, _ := json.Marshal(doc.Env); tokenContext.Match(raw) {
		t.Errorf("ci.yml's own env hands every job a token or a secret: %s", raw)
	}
	stub := newGoWindowsStub(t)
	t.Parallel()
	for _, problem := range goWindowsProblems(t, doc.Jobs["go-windows"], testFuncsIn, stub) {
		t.Error(problem)
	}
}

// goWindowsTestPackages maps each variable of the go-windows step to the
// package it names tests of.
var goWindowsTestPackages = map[string]string{
	"CLUSTER_TESTS": "cluster",
	"LAUNCH_TESTS":  "launch",
	"UPDATER_TESTS": "updater",
}

// testFuncsIn is the set of Test functions in internal/<pkg>'s test files,
// every platform's.
func testFuncsIn(pkg string) (map[string]bool, error) {
	files, err := filepath.Glob(filepath.Join("..", "..", "internal", pkg, "*_test.go"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no test file in internal/%s", pkg)
	}
	decl := regexp.MustCompile(`(?m)^func (Test\w+)\(t \*testing\.T\)`)
	out := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		for _, m := range decl.FindAllSubmatch(b, -1) {
			out[string(m[1])] = true
		}
	}
	return out, nil
}

// goWindowsProblems is what is wrong with the go-windows job;
// TestTheGoWindowsRuleRefusesEachBreak holds it.
func goWindowsProblems(t *testing.T, job map[string]any, funcs func(pkg string) (map[string]bool, error), stub goWindowsStub) []string {
	if job == nil {
		return []string{"ci.yml has no go-windows job"}
	}
	var problems []string
	if p, ok := job["permissions"]; ok {
		problems = append(problems, fmt.Sprintf("the go-windows job sets permissions %v: it needs none", p))
	}
	whole, err := json.Marshal(job)
	if err != nil {
		return append(problems, err.Error())
	}
	if tokenContext.Match(whole) {
		problems = append(problems, "the go-windows job reads a secret or the run's token: it runs off the pool, and holds none")
	}
	if _, ok := job["continue-on-error"]; ok {
		problems = append(problems, "the go-windows job has continue-on-error: a failed test would read as green")
	}
	if _, ok := job["timeout-minutes"]; !ok {
		problems = append(problems, "the go-windows job has no timeout-minutes")
	}
	steps, _ := job["steps"].([]any)
	runs := 0
	for i, s := range steps {
		step, _ := s.(map[string]any)
		where := fmt.Sprintf("the go-windows job's step %d (%v)", i+1, step["name"])
		if uses, _ := step["uses"].(string); strings.HasPrefix(uses, "actions/checkout@") {
			with, _ := step["with"].(map[string]any)
			if v := fmt.Sprint(with["persist-credentials"]); v != "false" {
				problems = append(problems, where+" checks out with persist-credentials "+v+", not false")
			}
		}
		if _, ok := step["continue-on-error"]; ok {
			problems = append(problems, where+" has continue-on-error: a failure there would read as green")
		}
		if _, ok := step["if"]; ok {
			problems = append(problems, where+" has an if: every step runs, or the job proves less than it says")
		}
		run, _ := step["run"].(string)
		if !strings.Contains(run, "go test") {
			continue
		}
		runs++
		if step["shell"] != "bash" {
			problems = append(problems, fmt.Sprintf("%s runs under shell %v, not bash", where, step["shell"]))
		}
		env, _ := step["env"].(map[string]any)
		for name, pkg := range goWindowsTestPackages {
			names := strings.Fields(fmt.Sprint(env[name]))
			if env[name] == nil || len(names) == 0 {
				problems = append(problems, fmt.Sprintf("%s names no test in %s", where, name))
				continue
			}
			have, err := funcs(pkg)
			if err != nil {
				problems = append(problems, fmt.Sprintf("%s: reading internal/%s's tests: %v", where, pkg, err))
				continue
			}
			for _, n := range names {
				if !have[n] {
					problems = append(problems, fmt.Sprintf("%s names %s in %s, which is no test of internal/%s",
						where, n, name, pkg))
				}
			}
		}
		if len(problems) > 0 {
			continue // Refused already, and the script takes a while to run.
		}
		for _, p := range stub.problems(t, run, env) {
			problems = append(problems, where+" "+p)
		}
	}
	if runs != 1 {
		problems = append(problems, fmt.Sprintf("the go-windows job has %d steps running go test, not 1", runs))
	}
	return problems
}

// goWindowsStub is what the go-windows step's script is run with: bash, and
// the folder of a `go` that answers with a canned output.
type goWindowsStub struct{ bash, dir string }

// newGoWindowsStub is called before t.Parallel: a program written while
// another test starts one can be refused as busy.
func newGoWindowsStub(t *testing.T) goWindowsStub {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so the go-windows step's script is UNCHECKED: %v", err)
	}
	stub := t.TempDir()
	// Each call's arguments are kept, one per line; the output and the exit
	// code are the called package's.
	if err := os.WriteFile(filepath.Join(stub, "go"), []byte("#!/bin/sh\n"+
		"for a; do pkg=${a##*/}; done\nprintf '%s\\n' \"$@\" > \"$ANSWERS/$pkg.args\"\n"+
		"cat \"$ANSWERS/$pkg.out\"\nexit \"$(cat \"$ANSWERS/$pkg.code\")\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return goWindowsStub{bash, stub}
}

// problems runs script, the go-windows step's own, against each output a `go`
// can answer with, and says where its exit code is not the one that output
// calls for. Read as text, `if true || grep …` or a `failed=1` dropped still
// holds every string a search looks for.
func (s goWindowsStub) problems(t *testing.T, script string, env map[string]any) []string {
	t.Helper()
	tests := map[string][]string{}
	for name, pkg := range goWindowsTestPackages {
		tests[pkg] = strings.Fields(fmt.Sprint(env[name]))
	}
	packages := slices.Sorted(maps.Keys(tests))
	// run gives the script each package's answer - every test passed, but for
	// broken, whose last test is answered by last - and returns whether the
	// script passed, and the arguments of each `go`.
	run := func(broken, last, code string) (bool, map[string][]string) {
		dir := t.TempDir()
		for _, pkg := range packages {
			var out strings.Builder
			exit := "0"
			for i, name := range tests[pkg] {
				fmt.Fprintf(&out, "=== RUN   %s\n", name)
				if pkg == broken && i == len(tests[pkg])-1 {
					out.WriteString(strings.ReplaceAll(last, "NAME", name))
					exit = code
					continue
				}
				fmt.Fprintf(&out, "--- PASS: %s (0.00s)\n", name)
			}
			for ext, content := range map[string]string{".out": out.String(), ".code": exit} {
				if err := os.WriteFile(filepath.Join(dir, pkg+ext), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
		// As GitHub runs `shell: bash`.
		cmd := exec.Command(s.bash, "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+s.dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"ANSWERS="+dir, "RUNNER_TEMP="+dir, "GITHUB_STEP_SUMMARY="+filepath.Join(dir, "summary"))
		for name, value := range env {
			cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%v", name, value))
		}
		err := cmd.Run()
		args := map[string][]string{}
		for _, pkg := range packages {
			if raw, err := os.ReadFile(filepath.Join(dir, pkg+".args")); err == nil {
				args[pkg] = strings.Split(strings.TrimSpace(string(raw)), "\n")
			}
		}
		return err == nil, args
	}

	var problems []string
	passed, args := run("", "", "")
	if !passed {
		problems = append(problems, "fails although every test it names passed")
	}
	for _, pkg := range packages {
		at := slices.Index(args[pkg], "-run")
		if at < 0 || at+1 >= len(args[pkg]) {
			problems = append(problems, fmt.Sprintf("does not run internal/%s's tests by name (go %q)", pkg, args[pkg]))
			continue
		}
		pattern, err := regexp.Compile(args[pkg][at+1])
		if err != nil {
			problems = append(problems, fmt.Sprintf("runs internal/%s's tests by %q: %v", pkg, args[pkg][at+1], err))
			continue
		}
		for _, name := range tests[pkg] {
			if !pattern.MatchString(name) {
				problems = append(problems, fmt.Sprintf("does not run %s (-run %q)", name, pattern))
			}
			if pattern.MatchString(name+"Too") || pattern.MatchString("Another"+name) {
				problems = append(problems, fmt.Sprintf("runs tests that only hold %s in their name (-run %q is not anchored)", name, pattern))
			}
		}
	}
	if len(problems) > 0 {
		return problems
	}
	for _, pkg := range packages {
		for _, broken := range []struct{ what, last, code string }{
			{"a test failed", "--- FAIL: NAME (0.00s)\nFAIL\n", "1"},
			{"a test is missing", "", "0"},
			{"a test was skipped", "--- SKIP: NAME (0.00s)\n", "0"},
			{"only a subtest passed", "    --- PASS: NAME (0.00s)\n", "0"},
			{"go test failed after every test passed", "--- PASS: NAME (0.00s)\npanic: later\n", "2"},
		} {
			if passed, _ := run(pkg, broken.last, broken.code); passed {
				return []string{fmt.Sprintf("passes although, in internal/%s, %s", pkg, broken.what)}
			}
		}
	}
	return problems
}

// TestTheGoWindowsRuleRefusesEachBreak: the job as ci.yml has it passes, and
// each way it could hold something, or pass without running what it names, is
// refused.
func TestTheGoWindowsRuleRefusesEachBreak(t *testing.T) {
	base := workflowJobs(t, "ci.yml")["go-windows"]
	if base == nil {
		t.Fatal("ci.yml has no go-windows job")
	}
	// Each package's tests, read once for every break.
	have := map[string]map[string]bool{}
	for _, pkg := range goWindowsTestPackages {
		var err error
		if have[pkg], err = testFuncsIn(pkg); err != nil {
			t.Fatal(err)
		}
	}
	funcs := func(pkg string) (map[string]bool, error) { return have[pkg], nil }
	stub := newGoWindowsStub(t)
	t.Parallel()
	t.Run("as ci.yml has it", func(t *testing.T) {
		t.Parallel()
		if p := goWindowsProblems(t, base, funcs, stub); len(p) != 0 {
			t.Errorf("the job as ci.yml has it is refused: %v", p)
		}
	})
	step := func(j map[string]any) map[string]any {
		for _, s := range j["steps"].([]any) {
			m := s.(map[string]any)
			if run, _ := m["run"].(string); strings.Contains(run, "go test") {
				return m
			}
		}
		t.Fatal("no step runs go test")
		return nil
	}
	env := func(j map[string]any) map[string]any { return step(j)["env"].(map[string]any) }
	script := func(old, new string) func(j map[string]any) {
		return func(j map[string]any) {
			run := step(j)["run"].(string)
			if strings.Count(run, old) != 1 {
				t.Fatalf("the step does not hold %q once, so the break was not applied", old)
			}
			step(j)["run"] = strings.Replace(run, old, new, 1)
		}
	}
	for name, breakIt := range map[string]func(j map[string]any){
		"permissions":              func(j map[string]any) { j["permissions"] = map[string]any{"contents": "write"} },
		"a secret":                 func(j map[string]any) { env(j)["T"] = "${{ secrets.X }}" },
		"the run's token":          func(j map[string]any) { env(j)["GH_TOKEN"] = "${{ github.token }}" },
		"the token by index":       func(j map[string]any) { env(j)["T"] = "${{ github['token'] }}" },
		"the token among the rest": func(j map[string]any) { env(j)["T"] = "${{ toJSON(github.*) }}" },
		"the token for the job":    func(j map[string]any) { j["env"] = map[string]any{"T": "${{ toJSON(github) }}"} },
		"continue-on-error":        func(j map[string]any) { j["continue-on-error"] = true },
		"no timeout":               func(j map[string]any) { delete(j, "timeout-minutes") },
		"a token left behind":      func(j map[string]any) { delete(j["steps"].([]any)[0].(map[string]any), "with") },
		"a step's if":              func(j map[string]any) { step(j)["if"] = "false" },
		"a step's error ignored":   func(j map[string]any) { step(j)["continue-on-error"] = true },
		"a PASS check always true": script("if grep -qE", "if true || grep -qE"),
		"a PASS check of the name": script(`"^--- PASS: $name \("`, `"$name"`),
		"go's exit code ignored":   script(`exited $rc"; failed=1; }`, `exited $rc"; }`),
		"a missing test ignored":   script(`did not pass on Windows"; failed=1`, `did not pass on Windows"`),
		"exit 0":                   script("exit $failed", "exit 0"),
		"-run with no start":       script(`re="^(`, `re="(`),
		"-run with no end":         script(`'|'))\$"`, `'|'))"`),
		"a package left out":       script("for pkg in cluster launch updater", "for pkg in cluster launch"),
		"pwsh":                     func(j map[string]any) { step(j)["shell"] = "pwsh" },
		"a name of no test":        func(j map[string]any) { env(j)["LAUNCH_TESTS"] = "TestGone" },
		"no cluster test":          func(j map[string]any) { delete(env(j), "CLUSTER_TESTS") },
		"an empty launch list":     func(j map[string]any) { env(j)["LAUNCH_TESTS"] = " " },
		"no go test step":          func(j map[string]any) { j["steps"] = j["steps"].([]any)[:1] },
	} {
		raw, err := json.Marshal(base)
		if err != nil {
			t.Fatal(err)
		}
		var j map[string]any
		if err := json.Unmarshal(raw, &j); err != nil {
			t.Fatal(err)
		}
		breakIt(j)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(goWindowsProblems(t, j, funcs, stub)) == 0 {
				t.Error("the job is accepted")
			}
		})
	}
	if len(goWindowsProblems(t, nil, funcs, stub)) == 0 {
		t.Error("no go-windows job is accepted")
	}
}

// TestEveryActionIsPinnedToACommit. A tag or a branch of an action can be
// moved to other code; a full commit sha cannot. Every `uses:` of every
// workflow, and of every local action wherever it is in the tree, names one,
// the repository's own `./` files excepted.
func TestEveryActionIsPinnedToACommit(t *testing.T) {
	root := filepath.Join("..", "..")
	if _, err := os.Stat(filepath.Join(root, ".github")); errors.Is(err, fs.ErrNotExist) {
		t.Skipf(".github is not in this tree, so its actions are UNCHECKED here: %v", err)
	}
	seen, problems, err := unpinnedActionsIn(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	if seen == 0 {
		t.Error("no `uses:` found in the tree: this test reads nothing")
	}

	// Which files are read.
	dir := t.TempDir()
	for file, read := range map[string]bool{
		".github/workflows/a.yml":        true,
		".github/workflows/b.yaml":       true,
		".github/actions/x/action.yml":   true,
		"tools/x/action.yml":             true,
		"tools/deep/er/action.yaml":      true,
		"action.yml":                     true,
		"web/node_modules/x/action.yml":  false,
		"charts/values.yaml":             false,
		".git/action.yml":                false,
		"tools/x/not-an-action.yml":      false,
		"tools/actions/action.yml/a.txt": false,
	} {
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("runs:\n  steps:\n    - uses: a/b@v1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, problems, err := unpinnedActionsIn(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(problems) > 0 != read {
			t.Errorf("%s: read %v, want %v (%v)", file, len(problems) > 0, read, problems)
		}
		if err := os.RemoveAll(filepath.Join(dir, strings.Split(file, "/")[0])); err != nil {
			t.Fatal(err)
		}
	}

	const sha = "3d3c42e5aac5ba805825da76410c181273ba90b1"
	for uses, pinned := range map[string]bool{
		"actions/checkout@" + sha:                       true,
		"owner/repo/.github/workflows/x.yml@" + sha:     true,
		"./.github/actions/setup-web":                   true,
		"actions/checkout@v7":                           false,
		"actions/checkout@v7.0.1":                       false,
		"actions/checkout@main":                         false,
		"actions/checkout@" + sha[:7]:                   false,
		"actions/checkout@" + sha + "0":                 false,
		"actions/checkout":                              false,
		"docker://alpine:3.24":                          false,
		"docker://alpine@sha256:" + sha + sha[:24]:      false,
		"owner/repo/.github/workflows/x.yml@release-v1": false,
	} {
		for where, file := range map[string]string{
			"a step":          "jobs:\n  a:\n    steps:\n      - uses: " + uses + "\n",
			"a job":           "jobs:\n  a:\n    uses: " + uses + "\n",
			"a local action":  "runs:\n  using: composite\n  steps:\n    - uses: " + uses + "\n",
			"a step, in flow": "jobs: {a: {steps: [{\"uses\": \"" + uses + "\"}]}}\n",
		} {
			if _, problems := unpinnedActions([]byte(file)); (len(problems) == 0) != pinned {
				t.Errorf("%s with uses: %s: %v, want pinned %v", where, uses, problems, pinned)
			}
		}
	}
}

// unpinnedActionsIn is unpinnedActions over the tree at root: every YAML file
// of .github, and every action.yml or action.yaml elsewhere, but for what git
// and the package managers keep there.
func unpinnedActionsIn(root string) (seen int, problems []string, err error) {
	github := filepath.Join(root, ".github") + string(os.PathSeparator)
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == ".git" || name == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(file)
		if ext != ".yml" && ext != ".yaml" || d.Name() != "action"+ext && !strings.HasPrefix(file, github) {
			return nil
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		refs, found := unpinnedActions(raw)
		seen += refs
		for _, p := range found {
			problems = append(problems, filepath.ToSlash(file)+": "+p)
		}
		return nil
	})
	return seen, problems, err
}

// pinnedAction is an action or a reusable workflow at a full commit sha.
var pinnedAction = regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`)

// unpinnedActions counts the `uses:` of a workflow's or an action's jobs and
// steps, and names each that is neither the repository's own nor pinned.
func unpinnedActions(raw []byte) (seen int, problems []string) {
	type step struct {
		Uses string `json:"uses"`
	}
	var doc struct {
		Jobs map[string]struct {
			step
			Steps []step `json:"steps"`
		} `json:"jobs"`
		Runs struct {
			Steps []step `json:"steps"`
		} `json:"runs"`
	}
	// Strict, as runsOnProblems reads a workflow: a key written twice would
	// hide the first.
	strict, err := yaml.YAMLToJSONStrict(raw)
	if err == nil {
		err = json.Unmarshal(strict, &doc)
	}
	if err != nil {
		return 0, []string{err.Error()}
	}
	all := doc.Runs.Steps
	for _, id := range slices.Sorted(maps.Keys(doc.Jobs)) {
		all = append(append(all, doc.Jobs[id].step), doc.Jobs[id].Steps...)
	}
	for _, s := range all {
		if s.Uses == "" {
			continue
		}
		seen++
		if !strings.HasPrefix(s.Uses, "./") && !pinnedAction.MatchString(s.Uses) {
			problems = append(problems, fmt.Sprintf("uses: %s is not pinned to a full commit sha", s.Uses))
		}
	}
	return seen, problems
}

// secretsContext is the secrets context in any form an expression allows:
// secrets.NAME, secrets['NAME'], toJSON(secrets), in any case.
var secretsContext = regexp.MustCompile(`(?i)\bsecrets\b`)

// tokenContext is secretsContext, or the run's token: github.token, a
// variable named for it, or github used in any way but `github.` and another
// name - github['token'], toJSON(github), github.*, `github || x` - since the
// whole context holds the token. github/ and github- start a path or a longer
// name, never an expression.
var tokenContext = regexp.MustCompile(`(?i)\bsecrets\b|\b(gh|github)_token\b|` +
	`\bgithub\b(\s*\.\s*(token\b|[^\s\w]|$)|\s*([^\s./-]|$))`)

func TestTokenContextReadsEveryWayToTheToken(t *testing.T) {
	for text, holds := range map[string]bool{
		"${{ github.token }}":                       true,
		"${{ GitHub . Token }}":                     true,
		"${{ github['token'] }}":                    true,
		"${{ github [ 'token' ] }}":                 true,
		"${{ toJSON(github) }}":                     true,
		"${{ toJSON( github ) }}":                   true,
		"${{ toJSON(github.*) }}":                   true,
		"${{ toJSON(github . *) }}":                 true,
		"${{ join(github.*, ' ') }}":                true,
		"${{ github }}":                             true,
		"${{ github || '' }}":                       true,
		"${{ format('{0}', github, 'x') }}":         true,
		"${{ secrets.X }}":                          true,
		"${{ toJSON(secrets) }}":                    true,
		"GH_TOKEN":                                  true,
		"GITHUB_TOKEN":                              true,
		"${{ github.repository }}":                  false,
		"${{ github.event.pull_request.head.sha }}": false,
		"${{ toJSON(github.event) }}":               false,
		"https://github.com/thonicdev/kubetower":    false,
		"./.github/actions/setup-web":               false,
		"github-actions":                            false,
	} {
		// The rules match it in a job written out as JSON.
		raw, err := json.Marshal(map[string]string{"T": text})
		if err != nil {
			t.Fatal(err)
		}
		if got := tokenContext.Match(raw); got != holds {
			t.Errorf("%s: holds the token %v, want %v", raw, got, holds)
		}
	}
}

// shellCommands is a bash script's commands, one per entry: a line ending in
// a backslash is joined to the next.
func shellCommands(script string) []string {
	var out []string
	cur := ""
	for _, line := range strings.Split(script, "\n") {
		if strings.HasSuffix(strings.TrimRight(line, " "), "\\") {
			cur += strings.TrimSuffix(strings.TrimRight(line, " "), "\\") + " "
			continue
		}
		out = append(out, strings.TrimSpace(cur+line))
		cur = ""
	}
	return out
}

// replayProblems is what is wrong with a step running test-update.ps1, read
// as data: in pwsh, the script called first, with -RequireShortName passed as
// a bare switch and no -SkipRepro, then the exit-code line, and nothing else.
func replayProblems(shell any, run string) []string {
	var out []string
	if shell != "pwsh" {
		out = append(out, fmt.Sprintf("runs test-update.ps1 under shell %v, not pwsh", shell))
	}
	var lines []string
	for _, l := range strings.Split(run, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "& packaging/windows/test-update.ps1") {
		return append(out, "does not call packaging/windows/test-update.ps1 first: whatever runs before it may stop it")
	}
	end := 0
	for end < len(lines)-1 && strings.HasSuffix(lines[end], "`") {
		end++
	}
	var args []string
	for _, l := range lines[:end+1] {
		// The call is one command: a ; or | would run something after it in
		// the same line, a # would comment its switches out, a @ would splat
		// them from elsewhere.
		if strings.ContainsAny(l, ";|#@") {
			out = append(out, fmt.Sprintf("the call's line %q holds ; | # or @: the call is one command, its "+
				"arguments written out", l))
		}
		args = append(args, strings.Fields(strings.TrimSuffix(l, "`"))...)
	}
	short := 0
	for _, a := range args {
		switch {
		case strings.EqualFold(a, "-RequireShortName"):
			short++
		case len(a) > len("-RequireShortName") && strings.EqualFold(a[:len("-RequireShortName")+1], "-RequireShortName:"):
			out = append(out, fmt.Sprintf("passes %s: the switch is passed bare, never with a value", a))
		case strings.HasPrefix(strings.ToLower(a), "-skiprepro"):
			out = append(out, "passes -SkipRepro: the replay asks for every case")
		}
	}
	if short != 1 {
		out = append(out, "does not pass -RequireShortName once, as a bare switch")
	}
	const exit = "if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }"
	if rest := lines[end+1:]; len(rest) != 1 || rest[0] != exit {
		out = append(out, fmt.Sprintf("is not followed by %q alone: the script's exit code must be what the step "+
			"exits with (after the call: %q)", exit, rest))
	}
	return out
}

// TestTheWindowsUpdateRuleRefusesEachBreak: the job as ci.yml has it passes,
// and each way of weakening it is refused.
func TestTheWindowsUpdateRuleRefusesEachBreak(t *testing.T) {
	jobs := workflowJobs(t, "ci.yml")
	base := jobs["windows-update"]
	if base == nil {
		t.Fatal("ci.yml has no windows-update job")
	}
	read := map[string]any{"contents": "read"}
	if problems := windowsUpdateProblems(read, base); len(problems) > 0 {
		t.Fatalf("the job as ci.yml has it is refused: %v", problems)
	}
	clone := func() map[string]any {
		raw, _ := json.Marshal(base)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	step := func(job map[string]any, sub string) map[string]any {
		for _, s := range job["steps"].([]any) {
			m := s.(map[string]any)
			if run, _ := m["run"].(string); strings.Contains(run, sub) {
				return m
			}
		}
		t.Fatalf("no step runs %q", sub)
		return nil
	}
	for name, breakIt := range map[string]func(map[string]any) any{
		"workflow contents: write": func(j map[string]any) any { return map[string]any{"contents": "write"} },
		"job permissions":          func(j map[string]any) any { j["permissions"] = map[string]any{"contents": "write"}; return read },
		"a secret in the job env": func(j map[string]any) any {
			j["env"].(map[string]any)["TOKEN"] = "${{ secrets.SOMETHING }}"
			return read
		},
		"job continue-on-error": func(j map[string]any) any { j["continue-on-error"] = true; return read },
		"no timeout":            func(j map[string]any) any { delete(j, "timeout-minutes"); return read },
		"replay continue-on-error": func(j map[string]any) any {
			step(j, "test-update.ps1")["continue-on-error"] = true
			return read
		},
		"replay skipped by an if": func(j map[string]any) any {
			step(j, "test-update.ps1")["if"] = "false"
			return read
		},
		"replay without -RequireShortName": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "")
			return read
		},
		"replay with -SkipRepro": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = s["run"].(string) + " -SkipRepro"
			return read
		},
		"replay dropping its exit code": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }", "")
			return read
		},
		"no signature check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), "openssl pkeyutl -verify", "echo")
			return read
		},
		"no checksum check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), "sha256sum --check --strict", "cat")
			return read
		},
		"verify step continue-on-error": func(j map[string]any) any {
			step(j, "openssl pkeyutl")["continue-on-error"] = true
			return read
		},
		"replay with -RequireShortName:$false": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "-RequireShortName:$false")
			return read
		},
		"replay with exit 0 after the exit-code line": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = s["run"].(string) + "\nexit 0\n"
			return read
		},
		"replay with exit 0 before the exit-code line": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "if ($LASTEXITCODE", "exit 0\nif ($LASTEXITCODE")
			return read
		},
		"replay under shell: cmd": func(j map[string]any) any {
			step(j, "test-update.ps1")["shell"] = "cmd"
			return read
		},
		"; exit 0 after the replay's switch": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "-RequireShortName ; exit 0")
			return read
		},
		"| Out-Null after the replay's switch": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "-RequireShortName | Out-Null")
			return read
		},
		"the replay's switch commented out": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "# -RequireShortName")
			return read
		},
		"the replay's arguments splatted": func(j map[string]any) any {
			s := step(j, "test-update.ps1")
			s["run"] = strings.ReplaceAll(s["run"].(string), "-RequireShortName", "-RequireShortName @extra")
			return read
		},
		"; true after the signature check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), `-sigfile "$d/checksums.txt.sig"`, `-sigfile "$d/checksums.txt.sig"; true`)
			return read
		},
		"| cat after the checksum check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), "sha256sum --check --strict", "sha256sum --check --strict | cat")
			return read
		},
		"set +e before the checks": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), "openssl version", "set +e\nopenssl version")
			return read
		},
		"the checksum check under if !": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), `grep -F "  ./$name" checksums.txt | sha256sum --check --strict`,
				`if ! grep -F "  ./$name" checksums.txt | sha256sum --check --strict; then :; fi`)
			return read
		},
		"|| true after the signature check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), `-sigfile "$d/checksums.txt.sig"`, `-sigfile "$d/checksums.txt.sig" || true`)
			return read
		},
		"|| true after the checksum check": func(j map[string]any) any {
			s := step(j, "openssl pkeyutl")
			s["run"] = strings.ReplaceAll(s["run"].(string), "sha256sum --check --strict", "sha256sum --check --strict || true")
			return read
		},
		"secrets['FOO'] in the job env": func(j map[string]any) any {
			j["env"].(map[string]any)["TOKEN"] = "${{ secrets['FOO'] }}"
			return read
		},
		"toJSON(secrets) in the job env": func(j map[string]any) any {
			j["env"].(map[string]any)["ALL"] = "${{ toJSON(secrets) }}"
			return read
		},
		"a weaker replay step placed first": func(j map[string]any) any {
			weak := map[string]any{"name": "Replay, quickly", "run": "& packaging/windows/test-update.ps1 -SkipRepro\n"}
			j["steps"] = append([]any{weak}, j["steps"].([]any)...)
			return read
		},
		"checkout keeping its token": func(j map[string]any) any {
			for _, s := range j["steps"].([]any) {
				m := s.(map[string]any)
				if uses, _ := m["uses"].(string); strings.HasPrefix(uses, "actions/checkout@") {
					delete(m["with"].(map[string]any), "persist-credentials")
				}
			}
			return read
		},
	} {
		j := clone()
		perms := breakIt(j)
		if problems := windowsUpdateProblems(perms, j); len(problems) == 0 {
			t.Errorf("%s: not refused", name)
		}
	}
}

// TestAHandWrittenBodyWrapsAt100. guards' commits job runs
// test/commit-bodies.sh on a pull request's own commits, and not on a push to
// main (squash bodies are generated there) nor on a Renovate branch. The
// script refuses a body line over 100 characters, names the commit, and
// passes a merge commit and a line holding no space.
func TestAHandWrittenBodyWrapsAt100(t *testing.T) {
	jobs := workflowJobs(t, "guards.yml")
	i := stepWhere(jobs["commits"], runs("test/commit-bodies.sh"))
	if i < 0 {
		t.Fatal("guards.yml's commits job does not run test/commit-bodies.sh")
	}
	const want = "github.event_name == 'pull_request' && !startsWith(github.head_ref, 'renovate/')"
	if got := fmt.Sprint(steps(jobs["commits"])[i]["if"]); got != want {
		t.Errorf("the body check runs if %q, not %q: only a pull request's own commits, never main's or Renovate's", got, want)
	}
	const step = `bash test/commit-bodies.sh "origin/$BASE" HEAD`
	if got := strings.TrimSpace(fmt.Sprint(steps(jobs["commits"])[i]["run"])); got != step {
		t.Errorf("the body check runs %q, not %q: from the base branch to the head, its status the step's", got, step)
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so test/commit-bodies.sh is UNCHECKED: %v", err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "test", "commit-bodies.sh"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(subject, body string) {
		git("commit", "-q", "--allow-empty", "-m", subject, "-m", body)
	}
	git("init", "-q", "-b", "main")
	commit("chore: the base", "A squash body on main may run on "+strings.Repeat("and on ", 40)+"without a wrap.")
	base := git("rev-parse", "HEAD")
	git("switch", "-q", "-c", "topic")
	commit("fix: a wrapped body", "Every line of this body\nis short.")
	commit("docs: a link", "See\nhttps://example.invalid/"+strings.Repeat("a", 150))
	// 100 characters exactly, with a space, accented ones taking two bytes each.
	commit("docs: an accented line", strings.Repeat("é", 50)+" "+strings.Repeat("e", 49))
	git("switch", "-q", "main")
	commit("chore: main moves", "short")
	git("switch", "-q", "topic")
	git("merge", "-q", "--no-ff", "-m", "Merge main into topic", "-m", "A line git writes and nobody wraps: "+strings.Repeat("x ", 60), "main")
	wrapped := git("rev-parse", "HEAD")
	commit("fix: a long body", "A short line.\n"+strings.Repeat("w", 99)+" x\nshort again")
	commit("fix: a later commit", "short")
	long := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "fix: no blank line\n"+strings.Repeat("under the subject ", 9))
	run := func(from, to string) (string, error) {
		cmd := exec.Command(bash, script, from, to)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := run(base, wrapped); err != nil {
		t.Errorf("wrapped bodies, a link, 100 accented characters and a merge commit are refused (%v): %s", err, out)
	}
	out, err := run(base, long)
	if err == nil || !strings.Contains(out, "fix: a long body: message line 4 is 101 characters, more than 100") {
		t.Errorf("a 101-character line under an older commit, after a short one, passes or is not named (%v): %s", err, out)
	}
	if strings.Contains(out, "a wrapped body") || strings.Contains(out, "a link") || strings.Contains(out, "accented") ||
		strings.Contains(out, "Merge") || strings.Contains(out, "a later commit") {
		t.Errorf("a commit that wraps is named: %s", out)
	}
	if out, err := run(long, "HEAD"); err == nil || !strings.Contains(out, "message line 2 is 161 characters, more than 100") {
		t.Errorf("a long line right under the subject passes, or is not named (%v): %s", err, out)
	}
	if _, err := run("no-such-ref", "HEAD"); err == nil {
		t.Error("a range that cannot be read passes")
	} else if code := err.(*exec.ExitError).ExitCode(); code != 2 {
		t.Errorf("a range that cannot be read exits %d, not 2", code)
	}
}

// TestCiLintsTheWorkflows. A change to a workflow or a local action is linted
// in ci, not believed linted: ci.yml's actionlint job runs when detect says a
// workflow changed, runs actionlint with shellcheck, and fetches both pinned
// by version and checked against a digest before running either.
func TestCiLintsTheWorkflows(t *testing.T) {
	for _, problem := range actionlintProblems(workflowJobs(t, "ci.yml")) {
		t.Error(problem)
	}
	if got := actionlintProblems(map[string]map[string]any{}); len(got) == 0 {
		t.Error("a ci.yml without an actionlint job is not refused")
	}
	base := workflowJobs(t, "ci.yml")
	clone := func() map[string]map[string]any {
		raw, _ := json.Marshal(base)
		var out map[string]map[string]any
		_ = json.Unmarshal(raw, &out)
		return out
	}
	step := func(jobs map[string]map[string]any, job, sub string) map[string]any {
		for _, s := range jobs[job]["steps"].([]any) {
			m := s.(map[string]any)
			if run, _ := m["run"].(string); strings.Contains(run, sub) {
				return m
			}
		}
		t.Fatalf("no step of %s runs %q", job, sub)
		return nil
	}
	edit := func(m map[string]any, old, new string) {
		run := m["run"].(string)
		if !strings.Contains(run, old) {
			t.Fatalf("%q is not in the step", old)
		}
		m["run"] = strings.Replace(run, old, new, 1)
	}
	for name, breakIt := range map[string]func(map[string]map[string]any){
		"|| true after the digest check": func(j map[string]map[string]any) {
			edit(step(j, "actionlint", "sha256sum --check --strict"), "sha256sum --check --strict", "sha256sum --check --strict || true")
		},
		"the digest check without pipefail": func(j map[string]map[string]any) {
			edit(step(j, "actionlint", "sha256sum --check --strict"), "set -euo pipefail", "set -eu")
		},
		"actionlint run before the check, in the same step": func(j map[string]map[string]any) {
			f := step(j, "actionlint", "sha256sum --check --strict")
			edit(f, "set -euo pipefail", "set -euo pipefail\n\"$RUNNER_TEMP/actionlint/actionlint\" -color -shellcheck \"$RUNNER_TEMP/actionlint/shellcheck\"")
		},
		"|| true after the lint": func(j map[string]map[string]any) {
			edit(step(j, "actionlint", `/actionlint" -color`), `-shellcheck "$d/shellcheck"`, `-shellcheck "$d/shellcheck" || true`)
		},
		"the lint continue-on-error": func(j map[string]map[string]any) {
			step(j, "actionlint", `/actionlint" -color`)["continue-on-error"] = true
		},
		"the lint at --severity=error": func(j map[string]map[string]any) {
			step(j, "actionlint", `/actionlint" -color`)["env"] = map[string]any{"SHELLCHECK_OPTS": "--severity=error"}
		},
		"detect no longer writing workflows": func(j map[string]map[string]any) {
			edit(step(j, "detect", `echo "workflows=$workflows"`), `echo "workflows=$workflows"; `, "")
		},
	} {
		j := clone()
		breakIt(j)
		if len(actionlintProblems(j)) == 0 {
			t.Errorf("%s: not refused", name)
		}
	}
}

// actionlintProblems is what is wrong with ci.yml's actionlint job, against
// TestCiLintsTheWorkflows.
func actionlintProblems(jobs map[string]map[string]any) []string {
	job, ok := jobs["actionlint"]
	if !ok {
		return []string{"ci.yml has no actionlint job: a workflow change is merged unlinted"}
	}
	var out []string
	outputs, _ := jobs["detect"]["outputs"].(map[string]any)
	if fmt.Sprint(outputs["workflows"]) != "${{ steps.d.outputs.workflows }}" {
		out = append(out, "ci.yml's detect job does not output workflows")
	}
	if !slices.Contains(needs(job), "detect") || fmt.Sprint(job["if"]) != "needs.detect.outputs.workflows == 'yes'" {
		out = append(out, fmt.Sprintf("ci.yml's actionlint job does not run on detect's workflows (needs %v, if %v)",
			needs(job), job["if"]))
	}
	env, _ := job["env"].(map[string]any)
	digest := regexp.MustCompile(`^[0-9a-f]{64}$`)
	version := regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	for _, tool := range []string{"ACTIONLINT", "SHELLCHECK"} {
		if !version.MatchString(fmt.Sprint(env[tool+"_VERSION"])) || !digest.MatchString(fmt.Sprint(env[tool+"_SHA256"])) {
			out = append(out, fmt.Sprintf("ci.yml's actionlint job does not pin %s by version and sha256 (%v, %v)",
				strings.ToLower(tool), env[tool+"_VERSION"], env[tool+"_SHA256"]))
		}
	}
	fetch := stepWhere(job, runs("sha256sum --check --strict"))
	lint := stepWhere(job, func(s map[string]any) bool {
		run, _ := s["run"].(string)
		return strings.Contains(run, `/actionlint" -color -shellcheck "`)
	})
	switch {
	case fetch < 0:
		out = append(out, "ci.yml's actionlint job checks no digest before it runs the tools")
	case lint < 0:
		out = append(out, "no step of ci.yml's actionlint job runs actionlint with shellcheck")
	case lint <= fetch:
		out = append(out, "ci.yml's actionlint job runs actionlint before, or in the same step as, it checks the digests")
	}
	// Each of the two steps fails the job when its command fails: no ||, no
	// continue-on-error, no if, and the digests read under pipefail, since
	// sha256sum reads them through a pipe.
	for _, i := range []int{fetch, lint} {
		if i < 0 {
			continue
		}
		s := steps(job)[i]
		run, _ := s["run"].(string)
		if s["continue-on-error"] != nil || s["if"] != nil {
			out = append(out, fmt.Sprintf("step %d of ci.yml's actionlint job can fail without failing the job "+
				"(continue-on-error or an if)", i))
		}
		for _, command := range shellCommands(run) {
			if (strings.Contains(command, "sha256sum --check") && !strings.HasSuffix(command, "| sha256sum --check --strict")) ||
				(strings.Contains(command, `/actionlint" -color`) && strings.ContainsAny(command, ";|&")) {
				out = append(out, fmt.Sprintf("ci.yml's actionlint job runs a check as part of a longer command "+
					"(%q): its failure would not fail the step", command))
			}
		}
	}
	if fetch >= 0 {
		if run, _ := steps(job)[fetch]["run"].(string); !strings.HasPrefix(run, "set -euo pipefail\n") {
			out = append(out, "ci.yml's digest check does not run under set -euo pipefail: a failed sha256sum in "+
				"its pipe would not fail the step")
		}
	}
	if lint >= 0 {
		lenv, _ := steps(job)[lint]["env"].(map[string]any)
		if got := fmt.Sprint(lenv["SHELLCHECK_OPTS"]); got != "--severity=warning" {
			out = append(out, fmt.Sprintf("ci.yml's actionlint runs shellcheck with %q, not --severity=warning", got))
		}
	}
	// detect writes the output the job runs on.
	if d := stepWhere(jobs["detect"], runs(`echo "workflows=$workflows"`)); d < 0 {
		out = append(out, "ci.yml's detect job never writes workflows=, so the actionlint job never runs")
	}
	return out
}
