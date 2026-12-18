package arch

// IDMatches reports whether the ending, in any case and with or without
// the prefix, names the end of id.
func IDMatches(id, ending string) bool { return endingMatches(id, ending) }

// FamilyOf returns the family of a kind, one of FamilyIntent,
// FamilyArchitecture, FamilyRecord and FamilyProduct; ok is false for a kind
// outside the set.
func FamilyOf(kind string) (family string, ok bool) {
	k, ok := kindOf(kind)
	return k.Family, ok
}
