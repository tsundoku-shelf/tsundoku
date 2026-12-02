// Package version holds the build version, shown in the User-Agent sent to metadata providers.
package version

// Version is "dev" for local builds; release builds set it with
// -ldflags "-X github.com/Jeansy91/tsundoku/internal/version.Version=1.2.3".
var Version = "dev"
