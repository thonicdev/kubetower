package launch

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/thonicdev/kubetower/internal/extras/custom"
)

// `kubetower skill install`: the skill KubeTower ships for the person's
// assistant to build a custom extra (internal/extras/custom, SKILL.md),
// written where Claude Code finds a person's skills. It answers and leaves,
// before the log file and the state directory: it starts nothing, reads no
// kubeconfig and reaches no console.

// skillUsage is what `kubetower skill` says when it is not given an install.
const skillUsage = "usage: kubetower skill install [--dir <skills folder>] " +
	"(default ~/.claude/skills; writes <folder>/" + custom.SkillName + "/" + custom.SkillFile + ")"

// runSkill runs `kubetower skill <args>`, saying on out where it wrote.
func runSkill(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "install" {
		return errors.New(skillUsage)
	}
	dir := ""
	for i := 1; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--dir" || arg == "-dir":
			if i+1 == len(args) {
				return errors.New(skillUsage)
			}
			i++
			dir = args[i]
		case strings.HasPrefix(arg, "--dir="):
			dir = strings.TrimPrefix(arg, "--dir=")
		default:
			return fmt.Errorf("%q: %s", arg, skillUsage)
		}
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("no home folder to write the skill in, give --dir: %w", err)
		}
		dir = filepath.Join(home, ".claude", "skills")
	}
	path, err := installSkill(dir)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\n", path)
	return nil
}

// installSkill writes SKILL.md in its own folder under dir, replacing the one
// a previous version wrote, and answers its path.
func installSkill(dir string) (string, error) {
	folder := filepath.Join(dir, custom.SkillName)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("the skill could not be written: %w", err)
	}
	path := filepath.Join(folder, custom.SkillFile)
	// Beside it first, then renamed: a skill half written is never read.
	next, err := os.CreateTemp(folder, "."+custom.SkillFile+"-*")
	if err != nil {
		return "", fmt.Errorf("the skill could not be written: %w", err)
	}
	_, err = next.Write(custom.Skill())
	if closeErr := next.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Chmod(next.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(next.Name(), path)
	}
	if err != nil {
		_ = os.Remove(next.Name())
		return "", fmt.Errorf("the skill could not be written: %w", err)
	}
	return path, nil
}
