package custom

import (
	"bytes"
	_ "embed"
)

// skill is the skill KubeTower ships for an assistant that builds a custom
// extra: the contract, the loop write → validate → propose through
// `kubetower mcp`, and a worked example. skill_test.go holds its copy of
// schema.json to the file and its example to Parse.
//
//go:embed SKILL.md
var skill []byte

// SkillName is the skill's name, as its front matter says it: the directory
// `kubetower skill install` writes it in.
const SkillName = "kubetower-custom-extra"

// SkillFile is the skill's file name.
const SkillFile = "SKILL.md"

// Skill is SKILL.md.
func Skill() []byte { return bytes.Clone(skill) }
