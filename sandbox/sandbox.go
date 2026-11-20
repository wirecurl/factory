// Package sandbox holds the default sandbox image's Dockerfile, so the
// server can build the image itself.
package sandbox

import _ "embed"

// Dockerfile builds the default sandbox image. It needs no build context.
//
//go:embed Dockerfile
var Dockerfile []byte
