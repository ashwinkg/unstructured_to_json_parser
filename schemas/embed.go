package schemas

import "embed"

// FS embeds all built-in JSON Schema presets (*.json).
//
//go:embed *.json
var FS embed.FS
