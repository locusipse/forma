// Package arch reads the architecture graph: the nodes of a project written
// in the graph/ folder, their kinds and IDs, and the lint that fails a
// graph that is malformed.
package arch

// Kind families.
const (
	FamilyIntent       = "intent"
	FamilyArchitecture = "architecture"
	FamilyRecord       = "record"
	FamilyProduct      = "product"
)

type kindInfo struct {
	Name   string
	Prefix string
	Family string
}

// ProductKind is the kind of the one node at the top of the graph.
const ProductKind = "product"

// DropKind is the kind of what a person put in the inbox: its text, word for
// word.
const DropKind = "drop"

// kinds is the set of node kinds, in the order the docs list them. A kind
// outside it is an error.
var kinds = []kindInfo{
	{ProductKind, "PROD", FamilyProduct},
	{"feature", "FEAT", FamilyIntent},
	{"system", "SYS", FamilyArchitecture},
	{"service", "SVC", FamilyArchitecture},
	{"library", "LIB", FamilyArchitecture},
	{"data-model", "DM", FamilyArchitecture},
	{"command-line", "CLI", FamilyArchitecture},
	{"outside", "OUT", FamilyArchitecture},
	{"decision", "ADR", FamilyRecord},
	{"proposal", "PROP", FamilyRecord},
	{"question", "Q", FamilyRecord},
	{DropKind, "DROP", FamilyRecord},
}

func kindOf(name string) (kindInfo, bool) {
	for _, k := range kinds {
		if k.Name == name {
			return k, true
		}
	}
	return kindInfo{}, false
}

func kindOfPrefix(prefix string) (kindInfo, bool) {
	for _, k := range kinds {
		if k.Prefix == prefix {
			return k, true
		}
	}
	return kindInfo{}, false
}

// Kinds lists the node kinds.
func Kinds() []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = k.Name
	}
	return out
}

// Prefix returns the ID prefix of a kind.
func Prefix(kind string) (string, bool) {
	k, ok := kindOf(kind)
	return k.Prefix, ok
}
