package frontend

import (
	"embed"
	"fmt"
	"io/fs"
)

//go:embed all:dist
var assets embed.FS

func Files() (fs.FS, error) {
	root, err := fs.Sub(assets, "dist")
	if err != nil {
		return nil, err
	}
	for _, page := range []string{"index.html", "admin/index.html"} {
		if _, err := fs.Stat(root, page); err != nil {
			return nil, fmt.Errorf("run npm --prefix frontend run build before compiling NLang: %w", err)
		}
	}
	return root, nil
}
