package api

import (
	"context"
	"fmt"

	"mcpanel/internal/modrinth"
)

const (
	maxModDependencies    = 12
	maxModDependencyDepth = 4
)

type resolvedMod struct {
	project   string
	version   *modrinth.Version
	file      string
	installed bool
}

type dependencyOut struct {
	Project          string `json:"project"`
	File             string `json:"file"`
	Version          string `json:"version"`
	AlreadyInstalled bool   `json:"alreadyInstalled,omitempty"`
}

// primaryJarName picks the same file that modrinth.Download will download.
func primaryJarName(v *modrinth.Version) (string, bool) {
	var f *modrinth.File
	for i := range v.Files {
		if v.Files[i].Primary || f == nil {
			f = &v.Files[i]
		}
	}
	if f == nil || !modrinth.ValidFile(f.Filename) {
		return "", false
	}
	return f.Filename, true
}

// resolveModDependencies resolves the required Modrinth dependencies of the main
// version, recursively. Dependencies whose jar is already enabled in the folder are
// reported as installed and not downloaded again.
func (s *Server) resolveModDependencies(ctx context.Context, main *modrinth.Version, mcVersion, loader string, present map[string]bool) ([]resolvedMod, error) {
	out := []resolvedMod{}
	seen := map[string]bool{}
	planned := map[string]bool{}
	type item struct {
		project string
		depth   int
	}
	var queue []item
	push := func(v *modrinth.Version, depth int) {
		if depth > maxModDependencyDepth {
			return
		}
		for _, d := range v.Deps {
			if d.Type == "required" && d.ProjectID != "" {
				queue = append(queue, item{d.ProjectID, depth})
			}
		}
	}
	push(main, 1)
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if seen[it.project] {
			continue
		}
		seen[it.project] = true
		v, err := s.Modr.LatestVersion(ctx, it.project, mcVersion, loader)
		if err != nil {
			return nil, fmt.Errorf("required dependency %s: %w", it.project, err)
		}
		file, ok := primaryJarName(v)
		if !ok {
			return nil, fmt.Errorf("required dependency %s has no downloadable jar", it.project)
		}
		if present[file] {
			out = append(out, resolvedMod{project: it.project, version: v, file: file, installed: true})
			continue
		}
		if planned[file] {
			return nil, fmt.Errorf("two required dependencies use the same file name %s", file)
		}
		if len(out) >= maxModDependencies {
			return nil, fmt.Errorf("more than %d required dependencies; install them one by one", maxModDependencies)
		}
		planned[file] = true
		out = append(out, resolvedMod{project: it.project, version: v, file: file})
		push(v, it.depth+1)
	}
	return out, nil
}

func dependencyList(deps []resolvedMod) []dependencyOut {
	out := make([]dependencyOut, 0, len(deps))
	for _, d := range deps {
		out = append(out, dependencyOut{Project: d.project, File: d.file, Version: d.version.Number, AlreadyInstalled: d.installed})
	}
	return out
}
