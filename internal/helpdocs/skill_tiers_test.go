package helpdocs

import (
	"strings"
	"testing"
)

func TestSkillTiersCoverEveryEmbeddedSkill(t *testing.T) {
	tiers, err := SkillTiers()
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) != len(SkillNames()) {
		t.Fatalf("tiers = %v for Skills %v", tiers, SkillNames())
	}
	var core []string
	for _, name := range SkillNames() {
		if tiers[name] == TierCore {
			core = append(core, name)
		}
	}
	if got := strings.Join(core, ","); got != "panepals-records,panepals-send-message" {
		t.Fatalf("core Skills = %s", got)
	}
}

func TestSkillListShowsTierOnEveryLineCoreFirst(t *testing.T) {
	list, err := SkillList()
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(list)), "\n")
	var items []string
	for _, line := range lines {
		if strings.HasPrefix(line, "- ") {
			items = append(items, line)
		}
	}
	if len(items) != len(SkillNames()) {
		t.Fatalf("list has %d items for %d Skills:\n%s", len(items), len(SkillNames()), list)
	}
	seenOptional := false
	for _, item := range items {
		switch {
		case strings.HasSuffix(item, " ("+TierOptional+")"):
			seenOptional = true
		case strings.HasSuffix(item, " ("+TierCore+")"):
			if seenOptional {
				t.Fatalf("core Skill listed after an optional one:\n%s", list)
			}
		default:
			t.Fatalf("list item without a tier: %q", item)
		}
	}
	if !strings.Contains(string(list), "- `create-pr-review-comment` (optional)") {
		t.Fatalf("moved Skill missing from the list:\n%s", list)
	}
}
