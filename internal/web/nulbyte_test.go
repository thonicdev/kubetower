package web

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// No source file in this repository contains a NUL byte.
//
// **This is a tooling defect, not a coding one.** An editing pipeline can write a
// literal `\x00` where a space was typed, in Go and in JavaScript sources; a Go file
// then fails with `illegal character NUL`.
//
// The JavaScript cases are the nastier half, because a NUL inside a string literal
// is *valid* JavaScript: used as a key separator it works, since the write and the
// read agree, so nothing fails. What it costs is debugging a feature that looks
// broken from outside - a hand-seeded key with a space in it does not match a
// stored key with a NUL, and the two are indistinguishable in every tool that
// prints them.
//
// It also makes `grep` treat the file as binary, which silently empties any sweep
// over it.
//
// So: a byte no source file in this project has any reason to contain, checked once
// over the tree. Cheap, and it turns a class of invisible corruption into a red
// build.
//
// The console's bundle, `web/dist/ui`, is not a source file. Its sources spell the
// separator as an escape (`\u0000`, which this test accepts), and a minifier may
// print that escape as the byte itself, as Rolldown 1.5 does inside a template
// literal: the same string, in a file nobody edits or greps. The TypeScript it is
// built from is walked instead.
func TestNoSourceFileContainsANULByte(t *testing.T) {
	offenders, err := nulOffenders(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("walking the tree: %v", err)
	}

	if len(offenders) > 0 {
		t.Errorf("%d source file(s) contain a NUL byte:\n  %s\n\n"+
			"In Go this is a compile error and announces itself. In JavaScript it is a valid "+
			"string character, so the file works, `grep` treats it as binary and silently "+
			"matches nothing, and the only symptom is a feature that behaves strangely from "+
			"outside. Replace it with whatever character was meant — a space, every time so "+
			"far.", len(offenders), strings.Join(offenders, "\n  "))
	}
}

// The walk skips the generated bundle and nothing beside it: the same byte is
// planted in the bundle, next to it, and in each kind of source file.
func TestTheNULWalkSkipsOnlyTheBundle(t *testing.T) {
	root := t.TempDir()
	want := []string{
		"internal/a.go",
		"internal/web/static/a.js",
		"other/web/dist/ui/a.js",
		"web/app/a.tsx",
		"web/dist/a.js",
		"web/dist/uix/a.js",
		"web/scripts/a.mjs",
		"web/ui/src/a.ts",
	}
	for _, rel := range append([]string{"web/dist/ui/index.html", "web/dist/ui/assets/a.js"}, want...) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("a\n\x00"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	offenders, err := nulOffenders(root)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range offenders {
		path, found, _ := strings.Cut(o, " — ")
		if found != "1 NUL, first at line 2" {
			t.Errorf("%s: reported as %q", path, found)
		}
		got = append(got, strings.TrimPrefix(path, filepath.ToSlash(root)+"/"))
	}
	if !slices.Equal(got, want) {
		t.Errorf("files reported:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// nulOffenders walks root and names each source file holding a NUL byte.
func nulOffenders(root string) ([]string, error) {
	suffixes := []string{".go", ".js", ".mjs", ".ts", ".tsx", ".css", ".html", ".md", ".yml", ".yaml", ".ps1", ".mod", ".sum", ".example"}
	bundle := filepath.Join(root, "web", "dist", "ui")

	var offenders []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			switch info.Name() {
			case ".git", "node_modules", "vendor":
				return filepath.SkipDir
			}
			if path == bundle {
				return filepath.SkipDir
			}
			return nil
		}
		keep := false
		for _, s := range suffixes {
			if strings.HasSuffix(path, s) {
				keep = true
				break
			}
		}
		if !keep {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if n := bytes.Count(raw, []byte{0}); n > 0 {
			line := bytes.Count(raw[:bytes.IndexByte(raw, 0)], []byte("\n")) + 1
			offenders = append(offenders, filepath.ToSlash(path)+" — "+itoaNul(n)+" NUL, first at line "+itoaNul(line))
		}
		return nil
	})
	return offenders, err
}

func itoaNul(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
