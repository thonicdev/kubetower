package custom

import (
	"bytes"
	"errors"
	"strconv"
	"strings"
	"testing"
)

// block is the fenced block that follows marker in the skill.
func block(t *testing.T, marker string) string {
	t.Helper()
	_, after, ok := strings.Cut(string(Skill()), "<!-- "+marker+" -->\n```json\n")
	if !ok {
		t.Fatalf("the skill has no block after %q", marker)
	}
	body, _, ok := strings.Cut(after, "\n```")
	if !ok {
		t.Fatalf("the block after %q is not closed", marker)
	}
	return body
}

func TestTheSkillCarriesThisBuildsSchema(t *testing.T) {
	if got, want := block(t, "schema.json"), string(bytes.TrimRight(Schema(), "\n")); got != want {
		t.Errorf("the skill's schema is not schema.json:\n%s", got)
	}
}

func TestTheSkillsExampleValidates(t *testing.T) {
	m, err := Parse([]byte(block(t, "example")))
	if err != nil {
		t.Fatalf("the skill's example is refused: %v", err)
	}
	if m.ID != "node-cpu" || m.Version != "1.0.0" || len(m.Views) != len(Widgets) {
		t.Errorf("the example is not the one the skill describes: %+v", m)
	}
	// Every widget of the catalogue, once.
	seen := map[Widget]bool{}
	for _, v := range m.Views {
		seen[v.Widget] = true
	}
	for _, w := range Widgets {
		if !seen[w] {
			t.Errorf("the example draws no %s view", w)
		}
	}
}

// The refusal the skill quotes is the one the validator gives.
func TestTheSkillQuotesTheValidator(t *testing.T) {
	raw := strings.Replace(block(t, "example"), `"range": "6h"`, `"range": "2d"`, 1)
	_, err := Parse([]byte(raw))
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("Parse: %v", err)
	}
	quoted := "sources.prometheus[0]: 2d at 1m steps is 2881\n   points a series; at most 1440"
	if got := Reasons(err); len(got) != 1 || got[0].String() != strings.ReplaceAll(quoted, "\n   ", " ") {
		t.Errorf("the validator says %v", got)
	}
	if !strings.Contains(string(Skill()), quoted) {
		t.Error("the skill no longer quotes it")
	}
}

func TestTheSkillIsNamedAsItsDirectory(t *testing.T) {
	if !bytes.HasPrefix(Skill(), []byte("---\nname: "+SkillName+"\ndescription: ")) {
		t.Error("the skill's front matter does not name it " + SkillName)
	}
}

// The skill says the cap the store holds the assistant's proposals to.
func TestTheSkillSaysTheProposalCap(t *testing.T) {
	flat := strings.Join(strings.Fields(string(Skill())), " ")
	if want := "at most " + strconv.Itoa(MaxProposals) + " of yours waiting for review"; !strings.Contains(flat, want) {
		t.Errorf("the skill does not say %q", want)
	}
}
