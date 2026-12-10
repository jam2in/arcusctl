package store

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
)

func TestSaveZKTopologyReplacesFile(t *testing.T) {
	const ensemble = "test-ensemble"
	const original = "name: test-ensemble\n# original topology\n"
	home := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = home })

	dir := zkDir(ensemble)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, topologyYML)
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer previous.Close()

	if err := SaveZKTopology(ensemble, &topology.ZKTopology{Name: ensemble}); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(previous)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Errorf("open file changed to %q, want %q", data, original)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) == original {
		t.Error("topology path still contains the original file")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0600 {
		t.Errorf("file permissions = %o, want 600", got)
	}
}
