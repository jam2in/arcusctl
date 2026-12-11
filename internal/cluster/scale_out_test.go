package cluster

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func TestScaleOutSaveAddedRetryAfterTopologyFailure(t *testing.T) {
	home := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = home })
	topo := scaleOutTestTopology(false)
	raw := []byte("servicecode: svc\npath: /arcus\nzookeeper: zk:2181\nservers:\n  - address: old:11211\n")
	if err := store.SaveCluster("svc", map[string]string{"old:11211": "1.16.1"}, raw); err != nil {
		t.Fatal(err)
	}
	meta, err := store.LoadClusterMeta("svc")
	if err != nil {
		t.Fatal(err)
	}
	deployedAt := meta.DeployedAt
	filename := filepath.Join(internal.Config.Home, "clusters", "arcus", "svc", "topology.yml")
	// A directory at the topology path makes the final rename fail.
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filename, "block"), 0755); err != nil {
		t.Fatal(err)
	}
	servers := []topology.CacheServer{{Address: "new:11211"}}
	s := &scaleOut{topo: topo, edition: topology.CommunityEdition, meta: meta, version: "1.16.1"}
	if err := s.saveAdded(servers); err == nil {
		t.Fatal("expected topology save failure")
	}
	if len(s.topo.Servers) != 1 || len(s.meta.NodeVersions) != 1 {
		t.Fatal("failed save mutated in-memory cluster")
	}
	diskMeta, err := store.LoadClusterMeta("svc")
	if err != nil || diskMeta.NodeVersions["new:11211"] != "1.16.1" {
		t.Fatalf("metadata must be saved first: %v %v", diskMeta, err)
	}
	if err := os.RemoveAll(filename); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	s.meta = diskMeta
	if err := s.saveAdded(servers); err != nil {
		t.Fatal(err)
	}
	saved, err := store.LoadClusterTopology("svc")
	if err != nil || len(saved.Servers) != 2 || !diskMeta.DeployedAt.Equal(deployedAt) {
		t.Fatalf("saved=%v meta=%v err=%v", saved, diskMeta, err)
	}
	info, err := os.Stat(filename)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("topology permissions were changed: %v %v", info, err)
	}
	units, err := planScaleOut(saved, &topology.ClusterScaleOut{Servers: servers}, topology.CommunityEdition)
	if err != nil || !units[0].AlreadyAdded {
		t.Fatalf("completed addition should be skipped: %v %v", units, err)
	}
}

func TestPrintScaleOutPlanAndFailure(t *testing.T) {
	var out bytes.Buffer
	units := []scaleOutUnit{{Name: "old:11211", Servers: []topology.CacheServer{{Address: "old:11211"}}, AlreadyAdded: true}, {Name: "new:11211", Servers: []topology.CacheServer{{Address: "new:11211"}}}, {Name: "later:11211"}}
	printScaleOutPlan(&out, scaleOutTestTopology(false), topology.CommunityEdition, "1.16.1", units)
	for _, expected := range []string{"ACTION", "skip", "add", "/arcus/1.16.1"} {
		if !strings.Contains(out.String(), expected) {
			t.Fatalf("missing %s in %s", expected, out.String())
		}
	}
	out.Reset()
	s := &scaleOut{topo: scaleOutTestTopology(false), edition: topology.CommunityEdition, failed: "new:11211"}
	s.printStopped(&out, units, errors.New("start: failure"))
	if !strings.Contains(out.String(), "Not started: later:11211") || !strings.Contains(out.String(), "Failed:      new:11211") ||
		!strings.Contains(out.String(), "To give up new:11211 instead") || !strings.Contains(out.String(), "/arcus/cache_server_mapping/new:11211/svc") {
		t.Fatal(out.String())
	}
}
