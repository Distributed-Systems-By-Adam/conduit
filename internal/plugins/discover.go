// Package plugins discovers plugin identifiers from the plugins directory.
//
// PURPOSE
// The Go gateway must know which plugins exist and in what order to invoke
// hooks, without importing or executing plugin code. This package provides
// filename-based discovery that mirrors the Deno loader in
// runtime/plugins/loader.ts.
//
// DESIGN GOAL
// Keep the Go core plugin-agnostic: discover opaque IDs and ordering rules
// only. ABI validation, module import, and hook execution stay in the Deno
// runtime.
//
// DISCOVERY MODEL
// - Scan the configured plugins directory for top-level *.ts files
// - Ignore subdirectories
// - Derive plugin ID from filename by stripping the .ts suffix
//   (e.g. "001-auth.ts" → "001-auth")
// - Return an empty list when the directory does not exist
//
// ORDERING RULES
// Ordering must match runtime/plugins/loader.ts exactly:
// - Files matching ^(\d+)-.+\.ts$ sort by numeric prefix ascending
// - All other files sort after prefixed files, alphabetically by filename
// - Tie-break within the same order bucket is alphabetical by filename
//
// IMPORTANT INVARIANTS
// - Go never reads plugin source or validates hook exports
// - Discovery order must stay lockstep with the Deno loader
// - Plugin IDs are labels for IPC (hook + pluginId), not implementation hooks
//
// SAFETY MODEL
// This package is intentionally shallow. It does NOT attempt to:
// - import or type-check TypeScript modules
// - detect hot reload or filesystem watch events
// - enforce the plugin ABI (onLoad, beforeRequest, etc.)
package plugins

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var numericPrefixPattern = regexp.MustCompile(`^(\d+)-.+\.ts$`)

type pluginSortKey struct {
	filename string
	order    int
	name     string
}

// DiscoverIDs returns plugin IDs in Deno-loader order.
//
// Each ID is the plugin filename without the .ts extension. A missing
// pluginsDir returns nil IDs and no error.
func DiscoverIDs(pluginsDir string) ([]string, error) {
	entries, err := os.ReadDir(pluginsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read plugins dir %q: %w", pluginsDir, err)
	}

	filenames := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(entry.Name(), ".ts") {
			filenames = append(filenames, entry.Name())
		}
	}

	sorted := sortPluginFilenames(filenames)
	ids := make([]string, len(sorted))
	for index, filename := range sorted {
		ids[index] = strings.TrimSuffix(filename, ".ts")
	}
	return ids, nil
}

func sortPluginFilenames(filenames []string) []string {
	keys := make([]pluginSortKey, len(filenames))
	for index, filename := range filenames {
		keys[index] = toSortKey(filename)
	}
	sort.Slice(keys, func(left, right int) bool {
		if keys[left].order != keys[right].order {
			return keys[left].order < keys[right].order
		}
		return keys[left].name < keys[right].name
	})

	sorted := make([]string, len(keys))
	for index, key := range keys {
		sorted[index] = key.filename
	}
	return sorted
}

func toSortKey(filename string) pluginSortKey {
	match := numericPrefixPattern.FindStringSubmatch(filename)
	if len(match) == 2 {
		order, _ := strconv.Atoi(match[1])
		return pluginSortKey{filename: filename, order: order, name: filename}
	}
	return pluginSortKey{
		filename: filename,
		order:    int(^uint(0) >> 1),
		name:     filename,
	}
}
