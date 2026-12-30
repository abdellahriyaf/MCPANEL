package api

import (
	"net/http"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func mtime(f *os.File) time.Time {
	if fi, err := f.Stat(); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

type diskOut struct {
	ID         string `json:"id"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

type healthOut struct {
	Load       [3]float64 `json:"load"`
	CPUs       int        `json:"cpus"`
	MemTotalKB int        `json:"memTotalKB"`
	MemAvailKB int        `json:"memAvailKB"`
	UptimeSec  int        `json:"uptimeSec"`
	PanelRSSKB int        `json:"panelRssKB"`
	Disks      []diskOut  `json:"disks"`
	Simulated  bool       `json:"simulated"`
}

// ParseLoadavg reads the first three numbers of /proc/loadavg.
func ParseLoadavg(s string) (l [3]float64) {
	f := strings.Fields(s)
	for k := 0; k < 3 && k < len(f); k++ {
		l[k], _ = strconv.ParseFloat(f[k], 64)
	}
	return
}

// ParseMeminfo returns MemTotal and MemAvailable in kB.
func ParseMeminfo(s string) (total, avail int) {
	for _, ln := range strings.Split(s, "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "MemTotal:":
			total, _ = strconv.Atoi(f[1])
		case "MemAvailable:":
			avail, _ = strconv.Atoi(f[1])
		}
	}
	return
}

func readFile(p string) string { b, _ := os.ReadFile(p); return string(b) }

func (s *Server) health(w http.ResponseWriter, _ *http.Request, _ ctx) {
	h := healthOut{Disks: []diskOut{}, Simulated: s.Cfg.Dev}
	h.Load = ParseLoadavg(readFile("/proc/loadavg"))
	h.MemTotalKB, h.MemAvailKB = ParseMeminfo(readFile("/proc/meminfo"))
	if f := strings.Fields(readFile("/proc/uptime")); len(f) > 0 {
		u, _ := strconv.ParseFloat(f[0], 64)
		h.UptimeSec = int(u)
	}
	for _, ln := range strings.Split(readFile("/proc/self/status"), "\n") {
		if strings.HasPrefix(ln, "VmRSS:") {
			h.PanelRSSKB, _ = strconv.Atoi(strings.Fields(ln)[1])
		}
	}
	h.CPUs = strings.Count(readFile("/proc/cpuinfo"), "processor\t:")
	for _, i := range s.instances() {
		var st syscall.Statfs_t
		if syscall.Statfs(i.Dir, &st) == nil {
			h.Disks = append(h.Disks, diskOut{i.ID, st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize)})
		}
	}
	writeJSON(w, 200, h)
}
