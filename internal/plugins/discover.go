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

// DiscoverIDs returns plugin ids in the same order as the Deno loader.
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
