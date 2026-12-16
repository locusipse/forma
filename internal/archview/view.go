// Package archview writes the projections of an architecture graph that a
// person reads: the quick views as Markdown documents, and the diagram of
// one opened node as Mermaid.
//
// A projection is made from the loaded graph alone and is a pure function of
// it, so the same graph gives the same bytes. The graph must have no lint
// errors; the callers check that.
package archview

import (
	"sort"

	"github.com/locusipse/forma/internal/arch"
)

// A View is a lens on the graph with a renderer: the quick views of the
// design. Each is written to one file in the project's generated folder.
type View struct {
	Name    string                   // as typed in forma render <name>
	File    string                   // the file in generated/
	Summary string                   // one line for the usage message
	Render  func(g *arch.Graph) Page // reads the graph, writes the document
}

// A Page is a rendered view: the document and one line saying what it holds.
type Page struct {
	Text string
	Held string // such as "3 features in 2 systems"
}

// Folder is the folder of a project that holds the generated documents,
// beside graph/.
const Folder = "generated"

var views = []View{
	{Name: "product", File: "product.md", Summary: "the features written for the product, grouped by system, as a PRD", Render: renderProduct},
}

// Lookup finds a view by name.
func Lookup(name string) (View, bool) {
	for _, v := range views {
		if v.Name == name {
			return v, true
		}
	}
	return View{}, false
}

// Names lists the views, sorted.
func Names() []string {
	var out []string
	for _, v := range views {
		out = append(out, v.Name)
	}
	sort.Strings(out)
	return out
}
