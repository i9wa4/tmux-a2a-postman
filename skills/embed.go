// Package skills embeds the complete canonical Skill packages.
package skills

import "embed"

//go:embed */SKILL.md */references/*.md */scripts/* tiers.json
var Content embed.FS
