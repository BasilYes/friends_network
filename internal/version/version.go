// Package version exposes the build version shared by all friendsnet binaries.
package version

import "fmt"

// Version is the release version. It may be overridden at build time with
// -ldflags "-X github.com/basilyes/friends_network/internal/version.Version=...".
var Version = "dev"

// String returns the version of the named binary, e.g. "fnd dev".
func String(binary string) string {
	return fmt.Sprintf("%s %s", binary, Version)
}
