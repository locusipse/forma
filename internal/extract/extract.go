// Package extract drafts an intent map from the import graph of existing
// code: domains from folders, uses lines from imports, levels from the
// longest import chain. Cycles are findings, since they are where
// boundaries have already blurred.
package extract

import (
	"fmt"
	"path"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/code"
)

// Domain is one drafted domain.
type Domain struct {
	Name  string
	Path  string
	Level int
	Uses  []string
	Files int
}

// Draft is the drafted map.
type Draft struct {
	System  string
	Domains []*Domain
	Levels  int
	Cycles  [][]string // each a set of domains that import each other
	// Unplaced counts files in no domain's folder.
	Unplaced int
}

// By says what a drafted domain is.
type By int

const (
	// ByFolder makes each folder directly under the given one a domain.
	ByFolder By = iota
	// ByFile makes each source file directly under it a domain, for a flat
	// tree whose modules are files.
	ByFile
)

// Run drafts a map. paths maps each domain to its folder (ending in /) or
// file, relative to the tree's root; when it is empty, the domains are the
// folders, or with ByFile the files, directly under under (or the root).
// Unplaced counts the files under under that no domain holds.
func Run(system string, tree *code.Tree, paths map[string]string, under string, by By) *Draft {
	d := &Draft{System: system}
	under = strings.Trim(path.Clean("/"+under), "/")
	inUnder := func(f string) (string, bool) {
		if under == "" {
			return f, true
		}
		if !strings.HasPrefix(f, under+"/") {
			return "", false
		}
		return strings.TrimPrefix(f, under+"/"), true
	}
	if len(paths) == 0 {
		paths = map[string]string{}
		for _, f := range tree.Files {
			rel, ok := inUnder(f)
			if !ok {
				continue
			}
			i := strings.Index(rel, "/")
			switch {
			case by == ByFolder && i > 0:
				name := rel[:i]
				paths[name] = path.Join(under, name) + "/"
			case by == ByFile && i < 0:
				name := strings.TrimSuffix(rel, path.Ext(rel))
				if _, taken := paths[name]; taken { // a.h and a.c: one domain
					name = rel
				}
				paths[name] = f
			}
		}
	}
	type dp struct {
		name, path string
		folder     bool
	}
	var order []dp
	for n, p := range paths {
		if strings.HasSuffix(p, "/") || !strings.Contains(path.Base(p), ".") {
			order = append(order, dp{n, strings.TrimSuffix(path.Clean(p), "/") + "/", true})
		} else {
			order = append(order, dp{n, path.Clean(p), false})
		}
	}
	sort.Slice(order, func(i, j int) bool { return len(order[i].path) > len(order[j].path) })
	domainOf := func(file string) string {
		for _, o := range order {
			if (o.folder && strings.HasPrefix(file, o.path)) || (!o.folder && file == o.path) {
				return o.name
			}
		}
		return ""
	}
	byName := map[string]*Domain{}
	var names []string
	for n, p := range paths {
		byName[n] = &Domain{Name: n, Path: p}
		names = append(names, n)
	}
	sort.Strings(names)
	for _, f := range tree.Files {
		if dn := domainOf(f); dn != "" {
			byName[dn].Files++
		} else if _, ok := inUnder(f); ok {
			d.Unplaced++
		}
	}
	uses := map[string]map[string]bool{}
	for _, imp := range tree.Imports {
		if imp.Target == "" {
			continue
		}
		a, b := domainOf(imp.File), domainOf(imp.Target)
		if a == "" || b == "" || a == b {
			continue
		}
		if uses[a] == nil {
			uses[a] = map[string]bool{}
		}
		uses[a][b] = true
	}
	for _, n := range names {
		for u := range uses[n] {
			byName[n].Uses = append(byName[n].Uses, u)
		}
		sort.Strings(byName[n].Uses)
	}
	// strongly connected components, then the longest chain below each
	comp := scc(names, uses)
	compOf := map[string]int{}
	for i, c := range comp {
		for _, n := range c {
			compOf[n] = i
		}
		if len(c) > 1 {
			d.Cycles = append(d.Cycles, c)
		}
	}
	memo := map[int]int{}
	var height func(c int) int
	height = func(c int) int {
		if h, ok := memo[c]; ok {
			return h
		}
		memo[c] = 0
		h := 0
		for _, n := range comp[c] {
			for u := range uses[n] {
				if cu := compOf[u]; cu != c {
					if x := height(cu) + 1; x > h {
						h = x
					}
				}
			}
		}
		memo[c] = h
		return h
	}
	for _, n := range names {
		dm := byName[n]
		dm.Level = height(compOf[n])
		if dm.Level+1 > d.Levels {
			d.Levels = dm.Level + 1
		}
		d.Domains = append(d.Domains, dm)
	}
	sort.SliceStable(d.Domains, func(i, j int) bool { return d.Domains[i].Level < d.Domains[j].Level })
	return d
}

// scc returns the strongly connected components of the graph, each sorted,
// in a stable order (Tarjan's algorithm).
func scc(names []string, edges map[string]map[string]bool) [][]string {
	index, low := map[string]int{}, map[string]int{}
	on := map[string]bool{}
	var stack []string
	var out [][]string
	i := 0
	var visit func(v string)
	visit = func(v string) {
		index[v], low[v] = i, i
		i++
		stack = append(stack, v)
		on[v] = true
		var next []string
		for w := range edges[v] {
			next = append(next, w)
		}
		sort.Strings(next)
		for _, w := range next {
			if _, seen := index[w]; !seen {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if on[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] == index[v] {
			var c []string
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[w] = false
				c = append(c, w)
				if w == v {
					break
				}
			}
			sort.Strings(c)
			out = append(out, c)
		}
	}
	for _, n := range names {
		if _, seen := index[n]; !seen {
			visit(n)
		}
	}
	return out
}

// LevelName names level i, lowest first.
func LevelName(i int) string { return fmt.Sprintf("level-%d", i) }

// Encode writes the draft as a map file that starts with a draft marker.
func (d *Draft) Encode(from string) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "// Drafted by forma extract from %s\n", from)
	b.WriteString("// Domains come from the layout's folders or files, uses lines from\n// imports, and levels from the longest import chain, lowest first.\n")
	b.WriteString("// Imports cannot tell features, terms, actors or policies: write them,\n")
	b.WriteString("// name the levels, then delete the draft line.\n")
	for _, c := range d.Cycles {
		fmt.Fprintf(&b, "// Finding: %s import each other, so they share a level and their uses\n// lines form a cycle that forma validate rejects.\n", strings.Join(c, ", "))
	}
	b.WriteString("\n")
	doc := &kdl.Document{Version: kdl.V2, QuoteStrings: true}
	doc.Nodes = append(doc.Nodes, kdl.NewNode("draft"))
	sys := kdl.NewNode("system")
	sys.AddArg(kdl.NewString(d.System))
	levels := kdl.NewNode("levels")
	for i := 0; i < d.Levels; i++ {
		levels.AddArg(kdl.NewString(LevelName(i)))
	}
	sys.AddChild(levels)
	for _, dm := range d.Domains {
		n := kdl.NewNode("domain")
		n.AddArg(kdl.NewString(dm.Name))
		n.SetProp("level", kdl.NewString(LevelName(dm.Level)))
		for _, u := range dm.Uses {
			un := kdl.NewNode("uses")
			un.AddArg(kdl.NewString(u))
			n.AddChild(un)
		}
		sys.AddChild(n)
	}
	doc.Nodes = append(doc.Nodes, sys)
	b.Write(doc.Tidy())
	return []byte(b.String())
}

// Layout writes the target layout that places each drafted domain.
func (d *Draft) Layout() string {
	var b strings.Builder
	b.WriteString("layout {\n")
	for _, dm := range d.Domains {
		fmt.Fprintf(&b, "    domain %q path=%q\n", dm.Name, dm.Path)
	}
	b.WriteString("}\n")
	return b.String()
}
