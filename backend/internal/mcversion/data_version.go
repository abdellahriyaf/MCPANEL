package mcversion

// Row per release is the DataVersion saved in world and player files
// (minecraft.wiki/w/Data_version, read 2026-12-30). Snapshots, pre-releases and
// releases newer than this table stay unknown on purpose: the panel must not
// guess that a save was made by the newest game.
var releaseDataVersions = map[int]string{
	1139: "1.12", 1241: "1.12.1", 1343: "1.12.2",
	1519: "1.13", 1628: "1.13.1", 1631: "1.13.2",
	1952: "1.14", 1957: "1.14.1", 1963: "1.14.2", 1968: "1.14.3", 1976: "1.14.4",
	2225: "1.15", 2227: "1.15.1", 2230: "1.15.2",
	2566: "1.16", 2567: "1.16.1", 2578: "1.16.2", 2580: "1.16.3", 2584: "1.16.4", 2586: "1.16.5",
	2724: "1.17", 2730: "1.17.1",
	2860: "1.18", 2865: "1.18.1", 2975: "1.18.2",
	3105: "1.19", 3117: "1.19.1", 3120: "1.19.2", 3218: "1.19.3", 3337: "1.19.4",
	3463: "1.20", 3465: "1.20.1", 3578: "1.20.2", 3698: "1.20.3", 3700: "1.20.4", 3837: "1.20.5", 3839: "1.20.6",
	3953: "1.21", 3955: "1.21.1", 4080: "1.21.2", 4082: "1.21.3", 4189: "1.21.4", 4325: "1.21.5",
	4435: "1.21.6", 4438: "1.21.7", 4440: "1.21.8", 4554: "1.21.9", 4556: "1.21.10", 4671: "1.21.11",
	4787: "26.1", 4788: "26.1.1", 4790: "26.1.2", 4903: "26.2", 5023: "26.3", 5136: "26.4", 5141: "26.4.1",
}

// OldestDataVersion is the save number of 1.12, the oldest release the panel targets.
const OldestDataVersion = 1139

// LatestDataVersion is the newest release save number in the table (26.4.1).
const LatestDataVersion = 5141

// FromDataVersion returns the release version that saves files with this
// DataVersion, and whether it is in the table.
func FromDataVersion(dv int) (string, bool) {
	s, ok := releaseDataVersions[dv]
	return s, ok
}

// NewerDataVersion reports whether dv is newer than every release in the table.
func NewerDataVersion(dv int) bool { return dv > LatestDataVersion }
