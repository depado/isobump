// Package version holds build metadata injected at build time.
package version

import "fmt"

// Set with -ldflags -X at build time (see Justfile and .goreleaser.yaml).
var (
	Version   = "unknown"
	Build     = "unknown"
	BuildDate = "unknown"
)

// String returns the version report printed by the version command.
func String() string {
	return fmt.Sprintf("Build: %s\nVersion: %s\nBuild Date: %s", Build, Version, BuildDate)
}
