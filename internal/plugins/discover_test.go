package plugins_test

import (
	"os"
	"path/filepath"
	"testing"

	"conduit/internal/plugins"
)

func TestDiscoverIDsOrdersNumericPrefixFirst(t *testing.T) {
	pluginsDir := t.TempDir()
	writePluginFile(t, pluginsDir, "010-second.ts")
	writePluginFile(t, pluginsDir, "002-first.ts")
	writePluginFile(t, pluginsDir, "alpha.ts")

	ids, err := plugins.DiscoverIDs(pluginsDir)
	if err != nil {
		t.Fatalf("DiscoverIDs() error = %v", err)
	}

	want := []string{"002-first", "010-second", "alpha"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for index, id := range ids {
		if id != want[index] {
			t.Fatalf("ids[%d] = %q, want %q", index, id, want[index])
		}
	}
}

func TestDiscoverIDsMissingDirReturnsEmpty(t *testing.T) {
	ids, err := plugins.DiscoverIDs(filepath.Join(t.TempDir(), "missing"))
	if err != nil {
		t.Fatalf("DiscoverIDs() error = %v", err)
	}
	if len(ids) != 0 {
		t.Fatalf("ids = %v, want empty", ids)
	}
}

func writePluginFile(t *testing.T, pluginsDir, filename string) {
	t.Helper()
	source := "export default {};\n"
	path := filepath.Join(pluginsDir, filename)
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
}
