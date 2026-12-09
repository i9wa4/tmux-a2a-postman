package helpdocs

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	skilldata "github.com/i9wa4/tmux-panepals/skills"
)

// Skill tiers. Every embedded Skill is always readable with
// `panepals skill <name>`; the tier only says how central it is.
const (
	TierCore     = "core"
	TierOptional = "optional"
)

// SkillTiers returns the tier of every embedded Skill from skills/tiers.json.
// It fails unless the file names exactly the embedded Skills with known tiers,
// so a new Skill cannot ship without a tier.
func SkillTiers() (map[string]string, error) {
	raw, err := skilldata.Content.ReadFile("tiers.json")
	if err != nil {
		return nil, fmt.Errorf("read skill tiers: %w", err)
	}
	var tiers map[string]string
	if err := json.Unmarshal(raw, &tiers); err != nil {
		return nil, fmt.Errorf("parse skill tiers: %w", err)
	}
	names := SkillNames()
	known := make(map[string]bool, len(names))
	for _, name := range names {
		known[name] = true
		switch tiers[name] {
		case TierCore, TierOptional:
		case "":
			return nil, fmt.Errorf("skill %q has no tier in skills/tiers.json", name)
		default:
			return nil, fmt.Errorf("skill %q has unknown tier %q; use %s or %s", name, tiers[name], TierCore, TierOptional)
		}
	}
	for name := range tiers {
		if !known[name] {
			return nil, fmt.Errorf("skills/tiers.json names %q, which is not an embedded Skill", name)
		}
	}
	return tiers, nil
}

// SkillList renders every embedded Skill with its tier, core first, one line each.
func SkillList() ([]byte, error) {
	tiers, err := SkillTiers()
	if err != nil {
		return nil, err
	}
	names := SkillNames()
	sort.SliceStable(names, func(i, j int) bool {
		a, b := tiers[names[i]], tiers[names[j]]
		if a != b {
			return a == TierCore
		}
		return names[i] < names[j]
	})
	var out strings.Builder
	out.WriteString("## Embedded Skills\n\n")
	for _, name := range names {
		fmt.Fprintf(&out, "- `%s` (%s)\n", name, tiers[name])
	}
	return []byte(out.String()), nil
}
