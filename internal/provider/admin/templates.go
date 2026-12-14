// Package admin embeds the provider console's page templates and static
// assets. The console is served from the provider itself; it never references
// an external origin.
package admin

import (
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"strings"
)

//go:embed *.html admin.css admin.js fonts
var files embed.FS

// FS returns the embedded console files.
func FS() fs.FS { return files }

// AssetNames are the static files served under /assets/.
var AssetNames = []string{
	"admin.css", "admin.js",
	"fonts/inter-400.woff2", "fonts/inter-500.woff2", "fonts/inter-600.woff2", "fonts/OFL.txt",
}

// layoutName is the shared page skeleton every console view renders through.
const layoutName = "layout.html"

// funcs are the shared template helpers.
var funcs = template.FuncMap{
	// shortfp shortens a fingerprint chip so it fits the header.
	"shortfp": func(s string) string {
		if len(s) > 16 {
			return s[:16] + "…"
		}
		return s
	},
	// join renders a string slice with a separator.
	"join": func(v []string, sep string) string { return strings.Join(v, sep) },
}

// Pages parses the shared layout together with each page template and returns
// them keyed by page name (the template file name without extension). Every
// page defines a "content" block; the layout renders around it.
func Pages() (map[string]*template.Template, error) {
	layout, err := template.New(layoutName).Funcs(funcs).ParseFS(files, layoutName)
	if err != nil {
		return nil, fmt.Errorf("parse layout: %w", err)
	}
	entries, err := fs.Glob(files, "*.html")
	if err != nil {
		return nil, err
	}
	pages := make(map[string]*template.Template, len(entries))
	for _, name := range entries {
		base := path.Base(name)
		if base == layoutName {
			continue
		}
		clone, err := layout.Clone()
		if err != nil {
			return nil, err
		}
		t, err := clone.ParseFS(files, base)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", base, err)
		}
		pages[strings.TrimSuffix(base, path.Ext(base))] = t
	}
	return pages, nil
}
