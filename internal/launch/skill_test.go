package launch

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/extras/custom"
)

// `kubetower skill install` is the skill's, never --install's: its `install`
// must not install the binary.
func TestSkillInstallIsNotTheBinarysInstall(t *testing.T) {
	o, answered, err := readRunOptions([]string{"skill", "install", "--dir", "x"}, nil)
	if err != nil || answered {
		t.Fatalf("readRunOptions: %v %v", answered, err)
	}
	if o.setup != "" || o.mcp || strings.Join(o.skill, " ") != "install --dir x" {
		t.Fatalf("read as %+v", o)
	}
	if o, _, _ := readRunOptions([]string{"skill"}, nil); o.skill == nil {
		t.Error("`kubetower skill` alone was not read as the skill command")
	}
}

func TestSkillInstallWritesTheShippedSkill(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, custom.SkillName, custom.SkillFile)
	for _, args := range [][]string{{"install", "--dir", dir}, {"install", "--dir=" + dir}} {
		var out bytes.Buffer
		if err := runSkill(args, &out); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if strings.TrimSpace(out.String()) != want {
			t.Errorf("%v said %q; want the path %s", args, out.String(), want)
		}
		got, err := os.ReadFile(want)
		if err != nil || !bytes.Equal(got, custom.Skill()) {
			t.Fatalf("%v: the file is not the shipped skill: %v", args, err)
		}
	}
	entries, _ := os.ReadDir(filepath.Join(dir, custom.SkillName))
	if len(entries) != 1 {
		t.Errorf("the skill's folder holds %d files; want SKILL.md alone", len(entries))
	}
}

func TestSkillInstallGoesToTheHomeSkillsByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(t.TempDir()) // a ~ left unexpanded lands here, never in the tree
	var out bytes.Buffer
	if err := runSkill([]string{"install"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", custom.SkillName, custom.SkillFile)); err != nil {
		t.Errorf("not in ~/.claude/skills: %v (said %q)", err, out.String())
	}
}

func TestSkillAnythingElseIsItsUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"remove"}, {"install", "--dir"}, {"install", "--overwrite"}} {
		if err := runSkill(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage: kubetower skill install") {
			t.Errorf("%v: %v", args, err)
		}
	}
}

func TestSkillInstallNeverReplacesAnEditedSkillUnlessForced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, custom.SkillName, custom.SkillFile)
	if err := runSkill([]string{"install", "--dir", dir}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// The same file again: nothing to do, and no complaint.
	before, _ := os.Stat(path)
	if err := runSkill([]string{"install", "--dir", dir}, &bytes.Buffer{}); err != nil {
		t.Fatalf("the same skill again: %v", err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Error("the same skill was written again")
	}

	edited := append(custom.Skill(), []byte("\nMy own note.\n")...)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	err := runSkill([]string{"install", "--dir", dir}, &bytes.Buffer{})
	if !errors.Is(err, errSkillChanged) || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("over an edited skill: %v, want a refusal naming --force", err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, edited) {
		t.Fatal("the edited skill was replaced without --force")
	}
	if err := runSkill([]string{"install", "--dir", dir, "--force"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, custom.Skill()) {
		t.Error("--force did not replace the edited skill")
	}
}

func TestSkillInstallExpandsTheHomeTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cwd := t.TempDir()
	t.Chdir(cwd)
	if err := runSkill([]string{"install", "--dir=~/skills"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "skills", custom.SkillName, custom.SkillFile)); err != nil {
		t.Errorf("not written under the home folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "~")); !os.IsNotExist(err) {
		t.Errorf("a folder named ~ was made: %v", err)
	}
}

// A SKILL.md that cannot be read cannot be told from the person's own: it is
// not replaced without --force.
func TestSkillInstallNeverReplacesAnUnreadableSkillUnlessForced(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, custom.SkillName, custom.SkillFile)
	// A folder where the file goes reads as an error other than absence.
	if err := os.MkdirAll(filepath.Join(path, "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := runSkill([]string{"install", "--dir", dir}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "could not be read") || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("over an unreadable skill: %v, want a refusal naming --force", err)
	}
	if _, err := os.Stat(filepath.Join(path, "kept")); err != nil {
		t.Errorf("what was there was touched: %v", err)
	}
}
