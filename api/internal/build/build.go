// Package build carries binary metadata injected at link time with
// -ldflags, falling back to development defaults.
package build

var (
	version = "dev"
	commit  = "none"
)

// Version returns the build version.
func Version() string { return version }

// Commit returns the VCS commit.
func Commit() string { return commit }
