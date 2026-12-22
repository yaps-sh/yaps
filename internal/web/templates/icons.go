package templates

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/a-h/templ"
)

// Icons are Phosphor SVGs (MIT, see icons/LICENSE-Phosphor.txt), inlined into
// the page so they take the text color and need no extra requests.
//
//go:embed icons/*.svg icons/LICENSE-Phosphor.txt
var iconFS embed.FS

var icons = loadIcons()

func loadIcons() map[string]string {
	files, err := fs.Glob(iconFS, "icons/*.svg")
	if err != nil {
		panic("templates: " + err.Error())
	}
	out := make(map[string]string, len(files))
	for _, f := range files {
		svg, err := iconFS.ReadFile(f)
		if err != nil {
			panic("templates: " + err.Error())
		}
		name := strings.TrimSuffix(path.Base(f), ".svg")
		out[name] = strings.Replace(string(svg), "<svg ", `<svg class="icon" aria-hidden="true" `, 1)
	}
	return out
}

// icon renders a decorative icon by its Phosphor name.
func icon(name string) templ.Component {
	svg, ok := icons[name]
	if !ok {
		panic("templates: unknown icon " + name)
	}
	return templ.Raw(svg)
}
