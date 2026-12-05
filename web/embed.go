// Package web holds the built browser view, embedded into the plandeck binary.
package web

import "embed"

// Dist is the output of `make web`; dist/ holds index.html and its assets.
//
//go:embed all:dist
var Dist embed.FS
