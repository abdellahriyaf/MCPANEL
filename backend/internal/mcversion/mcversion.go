// Package mcversion is the one place that decides what a Minecraft version can
// do. An unrecognised version has no capabilities: callers must not guess that
// it is the newest one.
package mcversion

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// ErrUnknown is returned by anything that would have to guess the version.
var ErrUnknown = errors.New("the panel cannot tell this server's Minecraft version, so nothing was changed; set the server's version and try again")

// DataVersion numbers, as saved inside world and player files.
const (
	DataFlattening = 1519 // 1.13
	DataComponents = 3837 // 1.20.5
)

// Releases 1.x[.y] and year versions 26.x[.y], with an optional pre-release tail.
var release = regexp.MustCompile(`^([0-9]{1,3})\.([0-9]{1,3})(?:\.([0-9]{1,3}))?(?:-(?:pre|rc|snapshot)-?[0-9]+)?$`)

// Version is a parsed version. The zero value is unknown.
type Version struct {
	Known               bool
	Major, Minor, Patch int
}

// Parse reads a version name. Weekly snapshots (24w14a) and other text are unknown.
func Parse(s string) Version {
	m := release.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}
	}
	n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
	v := Version{Known: true, Major: n(1), Minor: n(2), Patch: n(3)}
	if v.Major != 1 && v.Major < 26 {
		return Version{}
	}
	return v
}

// AtLeast reports whether the version is known and is 1.minor.patch or newer.
func (v Version) AtLeast(minor, patch int) bool {
	return v.Known && (v.Major >= 26 || v.Minor > minor || v.Minor == minor && v.Patch >= patch)
}

// Before reports whether the version is known and older than 1.minor.patch.
func (v Version) Before(minor, patch int) bool { return v.Known && !v.AtLeast(minor, patch) }

// AtLeastVersion reports whether v is known and the same as or newer than the
// named release (for example "1.16" or "1.21.11"). An unknown version or name
// answers false rather than guessing.
func (v Version) AtLeastVersion(name string) bool {
	r := Parse(name)
	if !v.Known || !r.Known {
		return false
	}
	if v.Major != r.Major {
		return v.Major > r.Major
	}
	if v.Minor != r.Minor {
		return v.Minor > r.Minor
	}
	return v.Patch >= r.Patch
}

// Group names the family of formats a version belongs to, or "" if unknown.
func (v Version) Group() string {
	switch {
	case !v.Known || v.Before(12, 0):
		return ""
	case v.Major >= 26:
		return "26.x"
	case v.AtLeast(21, 5):
		return "1.21.5-1.21.11"
	case v.AtLeast(20, 5):
		return "1.20.5-1.21.4"
	case v.AtLeast(17, 0):
		return "1.17-1.20.4"
	case v.AtLeast(13, 0):
		return "1.13-1.16"
	}
	return "1.12"
}
