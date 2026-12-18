package tui

import (
	"crypto/sha256"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// openDiagrams writes a page with a document's diagrams and opens it in the
// browser, which draws them. Only the drawing library comes from the
// internet; without it, the page shows the code.
func openDiagrams(path string, found []diagram) Effect {
	return func(m *Model) tea.Cmd {
		page, err := writeDiagrams(path, found)
		if err != nil {
			m.err = err
			return nil
		}
		return openInBrowser(page)(m)
	}
}

func writeDiagrams(path string, found []diagram) (string, error) {
	var b strings.Builder
	name := html.EscapeString(filepath.Base(path))
	fmt.Fprintf(&b, diagramPage, name, name, html.EscapeString(path))
	for i, d := range found {
		title := d.title
		if title == "" {
			title = fmt.Sprintf("Diagram %d", i+1)
		}
		fmt.Fprintf(&b, "<section><h2>%s</h2><pre class=\"mermaid\">%s</pre></section>\n", html.EscapeString(title), html.EscapeString(d.code))
	}
	b.WriteString(diagramEnd)
	// One page per document, written again each time.
	page := filepath.Join(os.TempDir(), fmt.Sprintf("rock-candy-diagrams-%x.html", sha256.Sum256([]byte(path))))
	return page, os.WriteFile(page, []byte(b.String()), 0o600)
}

// removeDiagrams deletes the pages written for diagrams, when Rock Candy closes.
func removeDiagrams() {
	pages, _ := filepath.Glob(filepath.Join(os.TempDir(), "rock-candy-diagrams-*.html"))
	for _, p := range pages {
		os.Remove(p)
	}
}

const diagramPage = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>%s · diagrams</title>
<style>
  :root { color-scheme: light dark; font-family: system-ui, sans-serif; }
  body { max-width: 1100px; margin: 2rem auto; padding: 0 1rem; }
  header p { opacity: .6; font-size: .9rem; }
  section { margin: 2.5rem 0; }
  pre.mermaid { white-space: pre-wrap; }
</style>
</head>
<body>
<header><h1>%s</h1><p>%s</p></header>
`

const diagramEnd = `<script type="module">
  import mermaid from "https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs";
  const dark = matchMedia("(prefers-color-scheme: dark)").matches;
  mermaid.initialize({ startOnLoad: true, theme: dark ? "dark" : "default" });
</script>
</body>
</html>
`
