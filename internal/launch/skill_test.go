package launch

import (
	"bytes"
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
	var out bytes.Buffer
	if err := runSkill([]string{"install"}, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude", "skills", custom.SkillName, custom.SkillFile)); err != nil {
		t.Errorf("not in ~/.claude/skills: %v (said %q)", err, out.String())
	}
}

func TestSkillAnythingElseIsItsUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"remove"}, {"install", "--dir"}, {"install", "--force"}} {
		if err := runSkill(args, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "usage: kubetower skill install") {
			t.Errorf("%v: %v", args, err)
		}
	}
}
