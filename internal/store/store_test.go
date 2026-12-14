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
	path := filepath.Join(dir, topologyYAML)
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

func TestSaveClusterTopologyPreservesMetadata(t *testing.T) {
	previous := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = previous })
	topo := &topology.ClusterTopology{
		ServiceCode: "test",
		Path:        "/arcus",
		ZooKeeper:   "zk:2181",
		Servers:     []topology.CacheServer{{Address: "h1:1"}, {Address: "h2:1"}},
	}
	versions := map[string]string{"h1:1": "1.2", "h2:1": "1.2"}
	if err := SaveCluster("test", versions, []byte("servicecode: test\n")); err != nil {
		t.Fatal(err)
	}
	before, err := LoadClusterMeta("test")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(clusterDir("test"), topologyYAML)
	if err := os.Chmod(target, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveClusterTopology("test", topo); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadClusterTopology("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Servers) != 2 || loaded.Path != topo.Path {
		t.Fatal(loaded)
	}
	after, err := LoadClusterMeta("test")
	if err != nil {
		t.Fatal(err)
	}
	if !before.DeployedAt.Equal(after.DeployedAt) || len(after.NodeVersions) != 2 {
		t.Fatal("metadata changed")
	}
	info, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatal("permissions changed")
	}
}
