package kdl

import "fmt"

// Version is a version of the KDL language.
type Version int

const (
	V1 Version = 1
	V2 Version = 2
)

// Position is a place in the source. Line and Column start at 1, and Column
// counts code points. Offset is in bytes from the start of the source. The
// zero Position means the element was not parsed from a source.
type Position struct {
	Offset int
	Line   int
	Column int
}

func (p Position) String() string { return fmt.Sprintf("%d:%d", p.Line, p.Column) }

// IsValid reports whether p came from a source.
func (p Position) IsValid() bool { return p.Line > 0 }

// Error is a syntax error.
type Error struct {
	Pos Position
	Msg string
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Pos, e.Msg) }

// Document is a KDL document.
//
// A parsed document keeps everything that was in its source: comments,
// spacing, the way each value was written, and every element commented out
// with a slashdash. Bytes writes an unchanged document back byte for byte,
// and writes a changed one with only the changed elements reformatted.
type Document struct {
	// Version is the version the document was parsed as, and the syntax
	// new and changed elements are written in. The zero value means V2.
	Version Version
	// QuoteStrings makes Bytes and Tidy write new and changed string
	// values in quotes even where version 2 allows them bare. Values
	// that were parsed and not changed keep the form they were written
	// in. Format is not affected.
	QuoteStrings bool
	// Nodes holds the top-level nodes in source order, including the ones
	// commented out with a slashdash.
	Nodes []*Node

	tail string // what follows the last node
}

// Node is a KDL node.
type Node struct {
	// Pos is where the node starts. For a commented-out node that is its
	// slashdash.
	Pos Position
	// CommentedOut is true for a node behind a slashdash.
	CommentedOut bool
	// Type is the type annotation, and Typed says whether there is one.
	Type  string
	Typed bool
	Name  string
	// Entries holds the arguments and properties in source order,
	// including the ones commented out with a slashdash.
	Entries []*Entry
	// Children is the node's children block, or nil if it has none. A
	// block with no nodes in it is not nil.
	Children *Block

	blocks []*Block // every block in source order, commented out or not

	parsed    bool
	lead      string // what precedes the node: blank lines, comments, indent
	slashdash string // the slashdash and what follows it, up to the node
	head      string // the type annotation and name as written
	tail      string // what follows the last entry or block, and the terminator
	origName  string
	origType  string
	origTyped bool
}

// Entry is an argument or a property of a node.
type Entry struct {
	Pos Position
	// CommentedOut is true for an entry behind a slashdash.
	CommentedOut bool
	// Key is the property name. IsProp is true for a property, whose key
	// can be the empty string, and false for an argument.
	Key    string
	IsProp bool
	Value  Value

	parsed    bool
	lead      string
	slashdash string
	raw       string
	orig      entryState
}

type entryState struct {
	key    string
	isProp bool
	value  Value
}

func (e *Entry) state() entryState { return entryState{e.Key, e.IsProp, e.Value} }

// Block is a children block.
type Block struct {
	// Pos is where the block starts. For a commented-out block that is its
	// slashdash.
	Pos Position
	// CommentedOut is true for a block behind a slashdash.
	CommentedOut bool
	// Nodes holds the block's nodes in source order, including the ones
	// commented out with a slashdash.
	Nodes []*Node

	parsed    bool
	lead      string
	slashdash string
	tail      string // what precedes the closing brace
}

// NewNode returns a node with the given name.
func NewNode(name string) *Node { return &Node{Name: name} }

// Arg returns an argument entry.
func Arg(v Value) *Entry { return &Entry{Value: v} }

// Prop returns a property entry.
func Prop(key string, v Value) *Entry { return &Entry{Key: key, IsProp: true, Value: v} }

// Args returns the node's arguments in order, leaving out the ones that
// are commented out.
func (n *Node) Args() []Value {
	var out []Value
	for _, e := range n.Entries {
		if !e.IsProp && !e.CommentedOut {
			out = append(out, e.Value)
		}
	}
	return out
}

// Prop returns the value of the property key. When the key is written more
// than once the rightmost wins, as KDL requires. A commented-out property
// is not found.
func (n *Node) Prop(key string) (Value, bool) {
	for i := len(n.Entries) - 1; i >= 0; i-- {
		e := n.Entries[i]
		if e.IsProp && !e.CommentedOut && e.Key == key {
			return e.Value, true
		}
	}
	return Value{}, false
}

// SetProp sets the property key, changing its rightmost entry if it has
// one and adding an entry if not.
func (n *Node) SetProp(key string, v Value) {
	for i := len(n.Entries) - 1; i >= 0; i-- {
		e := n.Entries[i]
		if e.IsProp && !e.CommentedOut && e.Key == key {
			e.Value = v
			return
		}
	}
	n.Entries = append(n.Entries, Prop(key, v))
}

// AddArg adds an argument after the node's other entries.
func (n *Node) AddArg(v Value) { n.Entries = append(n.Entries, Arg(v)) }

// ChildNodes returns the nodes of the children block, or nil if the node
// has none. It includes commented-out nodes.
func (n *Node) ChildNodes() []*Node {
	if n.Children == nil {
		return nil
	}
	return n.Children.Nodes
}

// AddChild adds a node at the end of the children block, creating the
// block if the node has none. It returns c.
func (n *Node) AddChild(c *Node) *Node {
	if n.Children == nil {
		n.Children = &Block{}
	}
	n.Children.Nodes = append(n.Children.Nodes, c)
	return c
}

// CommentedBlocks returns the node's commented-out children blocks.
func (n *Node) CommentedBlocks() []*Block {
	var out []*Block
	for _, b := range n.blocks {
		if b.CommentedOut {
			out = append(out, b)
		}
	}
	return out
}

// Active returns the nodes that are not commented out.
func Active(nodes []*Node) []*Node {
	var out []*Node
	for _, n := range nodes {
		if !n.CommentedOut {
			out = append(out, n)
		}
	}
	return out
}
