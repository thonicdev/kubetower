package launch

import (
	"bytes"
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
const skillUsage = "usage: kubetower skill install [--dir <skills folder>] [--force] " +
	"(default ~/.claude/skills; writes <folder>/" + custom.SkillName + "/" + custom.SkillFile + ")"

// runSkill runs `kubetower skill <args>`, saying on out where it wrote.
func runSkill(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "install" {
		return errors.New(skillUsage)
	}
	dir, force := "", false
	for i := 1; i < len(args); i++ {
		switch arg := args[i]; {
		case arg == "--force" || arg == "-force":
			force = true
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
		dir = "~/.claude/skills"
	}
	// A shell expands ~ in `--dir ~/x` but not in `--dir=~/x`: expanded here
	// either way, never a folder named ~.
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("no home folder to write the skill in, give --dir: %w", err)
		}
		dir = filepath.Join(home, dir[1:])
	}
	path, err := installSkill(dir, force)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s\n", path)
	return nil
}

// errSkillChanged refuses to write over a SKILL.md that is not this
// version's: it may hold the person's own edits.
var errSkillChanged = errors.New("differs from this version's skill, and may hold your edits; --force replaces it")

// installSkill writes SKILL.md in its own folder under dir and answers its
// path. The same file already there is left as it is; a different one is
// replaced only with force.
func installSkill(dir string, force bool) (string, error) {
	folder := filepath.Join(dir, custom.SkillName)
	path := filepath.Join(folder, custom.SkillFile)
	switch there, err := os.ReadFile(path); {
	case err == nil && bytes.Equal(there, custom.Skill()):
		return path, nil
	case err == nil && !force:
		return "", fmt.Errorf("%s %w", path, errSkillChanged)
	case err != nil && !os.IsNotExist(err) && !force:
		return "", fmt.Errorf("%s could not be read, so it is not replaced (--force replaces it): %w", path, err)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", fmt.Errorf("the skill could not be written: %w", err)
	}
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
