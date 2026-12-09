// Package skills embeds termetry's Agent Skills (#168): Markdown that teaches
// any AI agent (Claude Code, Copilot, Codex…) to write termetry dashboards.
// `termetry skills install` writes them where an agent reads skills. They are
// derived from docs/spec.md like the user guides, and tests validate every
// dashboard example in them.
package skills

import "embed"

// FS holds the skills, one folder each (today: termetry/, with SKILL.md and
// references/).
//
//go:embed termetry
var FS embed.FS

// Name is the skill's folder and its SKILL.md name.
const Name = "termetry"
