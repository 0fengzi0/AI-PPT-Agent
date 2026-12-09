package skillpacks

import "embed"

//go:embed manifest.json */SKILL.md schemas/*.json
var Files embed.FS
