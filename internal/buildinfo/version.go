// Package buildinfo provides the build identity shared with the desktop UI.
package buildinfo

import "regexp"

// Version is set once by scripts/build-desktop.ps1 using the Go linker.
// An ordinary go run/go build remains a development build.
var Version string

var versionPattern = regexp.MustCompile(`^V[0-9]{6}_[0-9]{4}(?:0[1-9]|[1-9][0-9])$`)

// String returns a readable version for desktop titles and API responses.
func String() string {
	if versionPattern.MatchString(Version) {
		return Version
	}
	return "开发版"
}
