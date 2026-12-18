package arch

// A shape says what one kind of line in a node may hold: how many
// arguments, which properties, which child lines.
type shape struct {
	minArgs, maxArgs int // maxArgs < 0 means no limit
	props            map[string]propSpec
	required         []string
	kids             []string
}

// A propSpec is the type of a property: a string, a boolean or one of a
// fixed set of strings.
type propSpec struct {
	boolean bool
	enum    []string
}

var (
	str  = propSpec{}
	flag = propSpec{boolean: true}
)

func enum(values ...string) propSpec { return propSpec{enum: values} }

// shapes holds the lines that may sit inside a node, by name. The line
// `node` is not here: its shape depends on its kind.
var shapes = map[string]shape{
	"intent":  {minArgs: 1, maxArgs: 1},
	"from":    {minArgs: 1, maxArgs: 1},
	"owns":    {minArgs: 1, maxArgs: -1},
	"text":    {minArgs: 1, maxArgs: 1},
	"pattern": {minArgs: 1, maxArgs: 1, props: map[string]propSpec{"version": str}, required: []string{"version"}},

	"requires": {minArgs: 1, maxArgs: 1, kids: []string{"uses"}},
	"uses":     {minArgs: 1, maxArgs: 1, props: map[string]propSpec{"access": str}},

	"exposes": {minArgs: 1, maxArgs: -1, kids: []string{"promise", "budget", "takes", "gives", "fails"}},
	"promise": {minArgs: 1, maxArgs: 1},
	"budget":  {minArgs: 1, maxArgs: 1, props: map[string]propSpec{"under": str}, required: []string{"under"}},
	"takes":   {minArgs: 1, maxArgs: -1},
	"gives":   {minArgs: 1, maxArgs: -1},
	"fails":   {minArgs: 1, maxArgs: -1},

	"invariant": {minArgs: 1, maxArgs: 1},
	"accept":    {minArgs: 1, maxArgs: 1, kids: []string{"given", "when", "then"}},
	"given":     {minArgs: 1, maxArgs: -1},
	"when":      {minArgs: 1, maxArgs: -1},
	"then":      {minArgs: 1, maxArgs: -1},

	"entity":     {minArgs: 1, maxArgs: 1, kids: []string{"field", "belongs-to"}},
	"field":      {minArgs: 1, maxArgs: 1, props: map[string]propSpec{"type": str, "unique": flag}, required: []string{"type"}},
	"belongs-to": {minArgs: 1, maxArgs: 1},

	"about":         {minArgs: 1, maxArgs: -1},
	"supersedes":    {minArgs: 1, maxArgs: 1},
	"superseded-by": {minArgs: 1, maxArgs: 1},
	"cites":         {minArgs: 1, maxArgs: 1, props: map[string]propSpec{"superseded": flag}},
	"option":        {minArgs: 1, maxArgs: 1},
	"recommend":     {minArgs: 1, maxArgs: 1},
}

// The lines a node of each family may hold. A data model also holds
// entities, and a feature owns and exposes nothing.
var (
	kidsFeature = []string{"intent", "pattern", "requires", "invariant", "accept", "from", "node"}
	kidsArch    = []string{"intent", "pattern", "requires", "exposes", "owns", "invariant", "accept", "from", "node"}
	kidsOutside = []string{"intent", "exposes", "from", "invariant"}
	kidsRecord  = map[string][]string{
		"decision": {"intent", "text", "from", "about", "supersedes", "superseded-by", "cites"},
		"proposal": {"intent", "text", "from", "about", "cites"},
		"question": {"intent", "text", "from", "about", "cites", "option", "recommend"},
	}
)

func kidsOf(kind string) []string {
	k, _ := kindOf(kind)
	switch {
	case kind == ProductKind:
		return nil // the product is a node folder; a KDL file holds no such line
	case kind == "outside":
		return kidsOutside
	case kind == "data-model":
		return append(append([]string{}, kidsArch...), "entity")
	case k.Family == FamilyIntent:
		return kidsFeature
	case k.Family == FamilyArchitecture:
		return kidsArch
	default:
		return kidsRecord[kind]
	}
}

// The properties of a node besides its kind and ID.
func propsOf(kind string) map[string]propSpec {
	k, _ := kindOf(kind)
	switch {
	case kind == ProductKind, kind == "outside":
		return nil
	case k.Family == FamilyIntent:
		return map[string]propSpec{"audience": enum("product", "internal")}
	case k.Family == FamilyArchitecture:
		return map[string]propSpec{"class": enum("burn", "budget", "migrate"), "state": enum("kept"), "flagged": flag}
	case kind == "decision":
		return map[string]propSpec{"status": enum("accepted", "superseded")}
	case kind == "proposal":
		return map[string]propSpec{"status": enum("open", "accepted", "rejected")}
	case kind == "question":
		return map[string]propSpec{"status": enum("open", "answered"), "undo": enum("cheap", "costly", "one-way")}
	}
	return nil
}
