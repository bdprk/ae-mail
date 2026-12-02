package main

import (
	"embed"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

//go:embed icons/*.svg
var iconFS embed.FS

//go:embed resources/icon.png
var logoPNG []byte

var (
	iconSet    = map[string]*ui.SVG{}
	logoBitmap *ui.Bitmap
)

func init() {
	logoBitmap, _ = ui.DecodeBitmapScaled(logoPNG, 96)
	entries, err := iconFS.ReadDir("icons")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".svg") {
			continue
		}
		data, err := iconFS.ReadFile(path.Join("icons", entry.Name()))
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".svg")
		iconSet[name] = ui.MustParseSVG(data)
	}
}

func icon(name string) *ui.SVG {
	return iconSet[name]
}
