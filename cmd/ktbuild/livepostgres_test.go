package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// postgresImageRef is how extras/cnpg/sql_live_test.go's local command finds
// the image ci.yml starts: it must find exactly one.
var postgresImageRef = regexp.MustCompile(`postgres:[^ ]+@sha256:[0-9a-f]{64}`)

// TestTheLivePostgresIsTheJobsOwn (#743, #744, #745). ci.yml's go job starts a
// Postgres for extras/cnpg's live suites on the host network:
//
//   - its superuser's password is drawn per job and given to the container
//     from the environment, Postgres asks for it on 127.0.0.1
//     (--auth-host=scram-sha-256; the image trusts that address otherwise),
//     and the step checks that `postgres` is refused;
//   - its address is the step's output, given to the named live step only, so
//     the main `go test` does not run the live suites a second time;
//   - the local command in sql_live_test.go reads the image from ci.yml
//     rather than naming one, so a bump cannot leave it behind.
//
// livePostgresProblems is the rule, held to a refusal of each part below.
func TestTheLivePostgresIsTheJobsOwn(t *testing.T) {
	comment, err := os.ReadFile(filepath.Join("..", "..", "extras", "cnpg", "sql_live_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	ci, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if errors.Is(err, fs.ErrNotExist) {
		t.Skipf("ci.yml is not in this tree (the image's build context excludes .github), so it is UNCHECKED here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, problem := range livePostgresProblems(workflowJobs(t, "ci.yml")["go"], string(ci), string(comment)) {
		t.Error(problem)
	}

	start := map[string]any{"name": "start postgres on the host network", "id": "postgres",
		"env": map[string]any{"POSTGRES_IMAGE": "postgres:18@sha256:" + strings.Repeat("a", 64)},
		"run": strings.Join([]string{
			`password=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')`,
			`echo "::add-mask::$password"`,
			`POSTGRES_PASSWORD=$password docker run -d --name "$name" --network host --memory=1g \`,
			`  -e POSTGRES_PASSWORD -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 "$POSTGRES_IMAGE"`,
			`if refused=$(PGPASSWORD=postgres docker exec -e PGPASSWORD "$name" psql -U postgres -tAc 'SELECT 1' 2>&1); then`,
			`  echo "FAIL"; exit 1`,
			`fi`,
			`if ! grep -q 'password authentication failed' <<< "$refused"; then`,
			`  echo "FAIL"; exit 1`,
			`fi`,
			`if ! PGPASSWORD=$password docker exec -e PGPASSWORD "$name" psql -U postgres -tAc 'SELECT 1'; then`,
			`  echo "FAIL"; exit 1`,
			`fi`,
			`echo "addr=127.0.0.1:$port" >> "$GITHUB_OUTPUT"`,
			`echo "KT_TEST_POSTGRES_PASSWORD=$password" >> "$GITHUB_ENV"`,
		}, "\n")}
	live := map[string]any{"name": "the cnpg live tests ran against postgres",
		"env": map[string]any{"KT_TEST_POSTGRES": "${{ steps.postgres.outputs.addr }}"}, "run": "go test -run TestLive ./extras/cnpg/"}
	main := map[string]any{"name": "go test -race", "run": "go test -race ./..."}
	goodCI := "POSTGRES_IMAGE: postgres:18@sha256:" + strings.Repeat("a", 64) + "\n"
	goodComment := "//\tPOSTGRES_IMAGE=$(grep -oE '" + postgresImageRef.String() + "' .github/workflows/ci.yml)\n" +
		"//\tdocker run --memory=1g -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 \"$POSTGRES_IMAGE\"\n"
	with := func(step map[string]any, key string, value any) map[string]any {
		out := map[string]any{}
		for k, v := range step {
			out[k] = v
		}
		out[key] = value
		return out
	}
	run := start["run"].(string)
	edit := func(old, new string) map[string]any {
		if !strings.Contains(run, old) {
			t.Fatalf("the sample start step has no %q to change", old)
		}
		return with(start, "run", strings.Replace(run, old, new, 1))
	}
	job := func(s ...any) map[string]any { return map[string]any{"steps": s} }
	for _, tc := range []struct {
		name        string
		job         map[string]any
		ci, comment string
		refused     bool
	}{
		{"as it should be", job(start, main, live), goodCI, goodComment, false},
		{"a fixed password", job(edit(`POSTGRES_PASSWORD=$password docker run`, `docker run -e POSTGRES_PASSWORD=postgres`), main, live), goodCI, goodComment, true},
		{"the password on the command line", job(edit(`POSTGRES_PASSWORD=$password docker run -d`, `docker run -d -e POSTGRES_PASSWORD="$password"`), main, live), goodCI, goodComment, true},
		{"the password not masked", job(edit(`echo "::add-mask::$password"`, `true`), main, live), goodCI, goodComment, true},
		{"127.0.0.1 trusted", job(edit(` -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256`, ``), main, live), goodCI, goodComment, true},
		{"the refusal of postgres unchecked", job(edit(`PGPASSWORD=postgres docker exec`, `PGPASSWORD=$password docker exec`), main, live), goodCI, goodComment, true},
		{"any failure taken for the refusal", job(edit(`grep -q 'password authentication failed' <<< "$refused"`, `true`), main, live), goodCI, goodComment, true},
		{"PGPASSWORD on docker's command line", job(edit(`PGPASSWORD=$password docker exec -e PGPASSWORD "$name"`, `docker exec -e PGPASSWORD="$password" "$name"`), main, live), goodCI, goodComment, true},
		{"the address in the job's environment", job(edit(`echo "addr=127.0.0.1:$port" >> "$GITHUB_OUTPUT"`,
			`echo "KT_TEST_POSTGRES=127.0.0.1:$port" >> "$GITHUB_ENV"`), main, live), goodCI, goodComment, true},
		{"the address also in the environment", job(edit(`echo "addr=127.0.0.1:$port" >> "$GITHUB_OUTPUT"`,
			`echo "addr=127.0.0.1:$port" >> "$GITHUB_OUTPUT"`+"\n"+`echo "KT_TEST_POSTGRES=127.0.0.1:$port" >> "$GITHUB_ENV"`), main, live), goodCI, goodComment, true},
		{"the address given to the main run", job(start, with(main, "env", live["env"]), live), goodCI, goodComment, true},
		{"the live step without the address", job(start, main, with(live, "env", map[string]any{})), goodCI, goodComment, true},
		{"no id on the start step", job(with(start, "id", "pg"), main, live), goodCI, goodComment, true},
		{"the comment names an image", job(start, main, live), goodCI,
			strings.Replace(goodComment, `"$POSTGRES_IMAGE"`, "postgres:18.7-trixie", 1), true},
		{"the comment without the lookup", job(start, main, live), goodCI,
			"//\tdocker run --memory=1g -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 \"$POSTGRES_IMAGE\"\n", true},
		{"the comment's Postgres trusts 127.0.0.1", job(start, main, live), goodCI,
			strings.Replace(goodComment, " -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256", "", 1), true},
		{"two images in ci.yml", job(start, main, live), goodCI + "  other: postgres:17@sha256:" + strings.Repeat("b", 64) + "\n", goodComment, true},
	} {
		got := livePostgresProblems(tc.job, tc.ci, tc.comment)
		if refused := len(got) > 0; refused != tc.refused {
			t.Errorf("%s: refused=%v, want %v (%v)", tc.name, refused, tc.refused, got)
		}
	}
}

// livePostgresProblems is what is wrong with ci.yml's go job (job), ci.yml's
// text (ci) and sql_live_test.go's text (comment) against
// TestTheLivePostgresIsTheJobsOwn.
func livePostgresProblems(job map[string]any, ci, comment string) []string {
	var problems []string
	start := stepWhere(job, func(s map[string]any) bool { return s["name"] == "start postgres on the host network" })
	live := stepWhere(job, func(s map[string]any) bool { return s["name"] == "the cnpg live tests ran against postgres" })
	if start < 0 || live < 0 {
		return []string{fmt.Sprintf("ci.yml's go job lacks the postgres start step (%d) or the live step (%d)", start, live)}
	}
	all := steps(job)
	if all[start]["id"] != "postgres" {
		problems = append(problems, fmt.Sprintf("the postgres start step's id is %v, not postgres, which the live step reads", all[start]["id"]))
	}
	run, _ := all[start]["run"].(string)
	for _, want := range []struct{ text, why string }{
		{`password=$(head -c 24 /dev/urandom`, "its password is not drawn per job"},
		{`echo "::add-mask::$password"`, "its password is not masked in the log"},
		{`POSTGRES_PASSWORD=$password docker run`, "its password is not handed to docker from the environment"},
		{`-e POSTGRES_PASSWORD -e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256`,
			"it trusts every connection from 127.0.0.1, so any password works"},
		{`PGPASSWORD=postgres docker exec -e PGPASSWORD "$name"`, "nothing checks that the password postgres is refused"},
		{`grep -q 'password authentication failed' <<< "$refused"`, "any failure of psql counts as the refusal of postgres"},
		{`echo "addr=127.0.0.1:$port" >> "$GITHUB_OUTPUT"`, "its address is not the step's output"},
		{`echo "KT_TEST_POSTGRES_PASSWORD=$password" >> "$GITHUB_ENV"`, "the live suites are not given its password"},
	} {
		if !strings.Contains(run, want.text) {
			problems = append(problems, "ci.yml's postgres: "+want.why+" (no "+want.text+")")
		}
	}
	if strings.Contains(run, "-e POSTGRES_PASSWORD=") || strings.Contains(run, "-e PGPASSWORD=") {
		problems = append(problems, "ci.yml's postgres: its password is on docker's command line, or fixed")
	}
	if strings.Contains(run, "KT_TEST_POSTGRES=") {
		problems = append(problems, "ci.yml's postgres: KT_TEST_POSTGRES is written to the environment, so the main go test runs the live suites too")
	}
	for i, step := range all {
		env, _ := step["env"].(map[string]any)
		_, has := env["KT_TEST_POSTGRES"]
		switch {
		case i == live && env["KT_TEST_POSTGRES"] != "${{ steps.postgres.outputs.addr }}":
			problems = append(problems, fmt.Sprintf("the live step's KT_TEST_POSTGRES is %v, not the start step's output", env["KT_TEST_POSTGRES"]))
		case i != live && has:
			problems = append(problems, fmt.Sprintf("ci.yml's go job's step %d (%s) is given KT_TEST_POSTGRES: only the live step runs the live suites", i+1, stepLabel(step)))
		}
	}
	if n := len(postgresImageRef.FindAllString(ci, -1)); n != 1 {
		problems = append(problems, fmt.Sprintf("ci.yml holds %d postgres images by digest, so sql_live_test.go's lookup does not name one", n))
	}
	if !strings.Contains(comment, "grep -oE '"+postgresImageRef.String()+"' .github/workflows/ci.yml") {
		problems = append(problems, "sql_live_test.go's local command does not read the image from ci.yml")
	}
	if regexp.MustCompile(`postgres:[0-9]`).MatchString(comment) {
		problems = append(problems, "sql_live_test.go's local command names an image, which a bump of ci.yml leaves behind")
	}
	if !strings.Contains(comment, `-e POSTGRES_INITDB_ARGS=--auth-host=scram-sha-256 "$POSTGRES_IMAGE"`) {
		problems = append(problems, "sql_live_test.go's local command starts a Postgres that trusts 127.0.0.1, unlike CI's")
	}
	return problems
}
