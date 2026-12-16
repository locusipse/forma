package arch

import kdl "github.com/locusipse/kdl-go"

// The helpers below read the lines of a node for the packages that derive
// from the graph, so that they need not copy the way the lint reads them.

// IDMatches reports whether the ending, in any case and with or without
// the prefix, names the end of id.
func IDMatches(id, ending string) bool { return endingMatches(id, ending) }

// Lines returns the active lines named name directly inside kn, in file order.
func Lines(kn *kdl.Node, name string) []*kdl.Node { return children(kn, name) }

// Prop returns the value of the property key of kn as written, or "".
func Prop(kn *kdl.Node, key string) string { return prop(kn, key) }

// FirstArg returns the first argument of kn, or "".
func FirstArg(kn *kdl.Node) string { return firstArg(kn) }

// FamilyOf returns the family of a kind, one of FamilyIntent,
// FamilyArchitecture and FamilyRecord; ok is false for a kind outside the set.
func FamilyOf(kind string) (family string, ok bool) {
	k, ok := kindOf(kind)
	return k.Family, ok
}
