// Package schema holds the JSON Schemas of Forma's manifests. The program
// embeds them so the reader and the published files cannot differ.
package schema

import _ "embed"

// Node is the schema of node.json, the manifest of a node or a record.
//
//go:embed node.schema.json
var Node []byte

// Pattern is the schema of pattern.json, the manifest of a pattern.
//
//go:embed pattern.schema.json
var Pattern []byte
