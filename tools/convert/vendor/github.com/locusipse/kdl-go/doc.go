// Package kdl reads and writes KDL documents, versions 1 and 2.
//
// The document model is lossless. A parsed Document keeps its comments, its
// spacing and the way each value was written, so Bytes returns an unchanged
// document byte for byte, and a changed one with only the changed elements
// rewritten. Nodes, entries and children blocks commented out with a
// slashdash stay in the document, marked CommentedOut, and every element
// carries the line and column it was read from.
//
//	doc, err := kdl.Parse(src)
//	if err != nil {
//		return err // a *kdl.Error, with a Position
//	}
//	for _, n := range kdl.Active(doc.Nodes) {
//		fmt.Println(n.Pos, n.Name, n.Args())
//	}
//	doc.Nodes[0].SetProp("version", kdl.NewString("1.1.0"))
//	out := doc.Bytes()
package kdl
