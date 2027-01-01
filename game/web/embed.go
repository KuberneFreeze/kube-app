// Package web holds the pages of the game, embedded in the binary.
package web

import "embed"

//go:embed player.html screen.html assets
var Files embed.FS
