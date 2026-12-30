package api

import (
	"strings"

	"mcpanel/internal/mcversion"
)

// javaForVersion replaces a vague "varies" hint with the minimum Java of a release version.
// Snapshots and unrecognised versions keep the profile's text.
func javaForVersion(mc, fallback string) string {
	if !strings.Contains(strings.ToLower(fallback), "var") {
		return fallback
	}
	v := mcversion.Parse(mc)
	switch {
	case !v.Known:
		return fallback
	case v.AtLeast(20, 5) && v.Major >= 26:
		return "25 or newer"
	case v.AtLeast(20, 5):
		return "21 or newer"
	case v.AtLeast(18, 0):
		return "17 or newer"
	case v.AtLeast(17, 0):
		return "16 or newer"
	}
	return "8"
}
