// Package forma holds the files of the plugin that the program carries: its
// skills and the documents they refer to.
package forma

import "embed"

// Plugin is the plugin's skills and references, under plugins/forma/.
//
//go:embed plugins/forma/skills plugins/forma/references
var Plugin embed.FS
