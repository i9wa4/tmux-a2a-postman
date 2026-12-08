// Package config embeds the standard configuration and resource manifest.
package config

import "embed"

//go:embed *.json panepals.md
var Content embed.FS
