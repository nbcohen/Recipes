package templates

import "embed"

// FS contains the bundled HTML templates.
//
//go:embed home_improved.gohtml recipe_detail.gohtml recipe_edit.gohtml recipes_list.gohtml tailwind_improved.gohtml
var FS embed.FS
