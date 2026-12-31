package templates

import "embed"

// FS contains the bundled HTML templates.
//
//go:embed home_improved.gohtml tailwind_improved.gohtml
var FS embed.FS
