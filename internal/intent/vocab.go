package intent

// spec describes one node of the vocabulary in one place: the properties
// it may carry and, by context name, the nodes it may hold.
type spec struct {
	props    []string
	children string // the context of its children, or "" for none
}

// vocab maps a context to the nodes allowed in it. A context is the
// kind of file at the top, or the node a child sits in.
var vocab = map[string]map[string]spec{
	"map": {
		"forma":   {},
		"system":  {props: []string{"version"}, children: "system"},
		"feature": {children: "feature"},
		"draft":   {},
	},
	"system": {
		"exports":  {children: "exports"},
		"levels":   {},
		"actor":    {props: []string{"enters", "kind"}},
		"term":     {props: []string{"means"}},
		"resource": {props: []string{"kind"}},
		"policy":   {props: []string{"applies"}, children: "policy"},
		"domain":   {props: []string{"level", "entry"}, children: "domain"},
	},
	"exports": {
		"op":   {props: []string{"as"}},
		"term": {},
	},
	"domain": {
		"owns":      {},
		"invariant": {props: []string{"id"}},
		"exposes":   {children: "exposes"},
		"uses":      {},
		"depends":   {},
		"quality":   {props: []string{"id", "measure", "limit"}},
		"domain":    {props: []string{"level", "entry"}, children: "domain"},
	},
	"exposes": {
		"op": {children: "op"},
	},
	"op": {
		"takes": {},
		"gives": {},
	},
	"policy": {
		"must":  {props: []string{"id"}},
		"never": {props: []string{"id"}},
	},
	"feature": {
		"in":         {},
		"touches":    {},
		"needs":      {},
		"calls":      {},
		"implements": {},
		"intent":     {},
		"accept":     {props: []string{"id", "priority", "at"}, children: "accept"},
		"quality":    {props: []string{"id", "measure", "limit", "at"}},
		"frozen":     {},
	},
	"accept": {
		"given": {},
		"when":  {},
		"then":  {},
	},
	"target-file": {
		"forma":  {},
		"target": {children: "target"},
	},
	"target": {
		"language":       {props: []string{"standard"}},
		"runtime":        {},
		"constraint":     {},
		"layout":         {children: "layout"},
		"boundary-check": {},
		"feature":        {children: "feature"},
		"requires":       {props: []string{"target", "version", "public"}},
		"bind":           {props: []string{"to"}},
		"unit":           {props: []string{"language"}, children: "target-unit"},
		"crossing":       {props: []string{"from", "to", "transport"}},
	},
	"layout": {
		"domain": {props: []string{"path"}},
		"terms":  {props: []string{"path"}},
	},
	"target-unit": {
		"runtime":    {},
		"constraint": {},
		"domain":     {props: []string{"path"}},
	},
	"atlas-file": {
		"forma": {},
		"atlas": {children: "atlas"},
	},
	"atlas": {
		"system": {props: []string{"at"}, children: "atlas-system"},
	},
	"atlas-system": {
		"system":   {props: []string{"at"}, children: "atlas-system"},
		"requires": {props: []string{"public"}},
	},
}

// VocabularyVersion is the version of the node vocabulary this program
// reads, written as forma "1" at the top of a file.
const VocabularyVersion = "1"
