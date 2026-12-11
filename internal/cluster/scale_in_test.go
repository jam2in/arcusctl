package cluster

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
	"go.yaml.in/yaml/v3"
)

func TestLoadOtherClusterInstallations(t *testing.T) {
	previous := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = previous })

	save := func(serviceCode string, versions map[string]string) {
		topo := &topology.ClusterTopology{ServiceCode: serviceCode, Path: "/arcus", Servers: []topology.CacheServer{{Address: "h1:1"}, {Address: "h2:1"}}}
		data, err := yaml.Marshal(topo)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.SaveCluster(serviceCode, versions, data); err != nil {
			t.Fatal(err)
		}
	}
	save("current", map[string]string{"h1:1": "9.9", "h2:1": "9.9"})
	save("other", map[string]string{"h1:1": "1.2", "h2:1": "1.3"})

	got, err := loadOtherClusterInstallations("current")
	if err != nil {
		t.Fatal(err)
	}
	want := map[installLocation]string{
		{Host: "h1", Path: "/arcus/1.2"}: "other",
		{Host: "h2", Path: "/arcus/1.3"}: "other",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("installations = %v, want %v", got, want)
	}

	save("broken", map[string]string{"h1:1": "1.2"})
	if _, err := loadOtherClusterInstallations("current"); err == nil {
		t.Fatal("a cluster without a recorded version must block --purge")
	}
	if err := os.Remove(filepath.Join(internal.Config.Home, "clusters", "arcus", "broken", "topology.yml")); err != nil {
		t.Fatal(err)
	}
	if _, err := loadOtherClusterInstallations("current"); err == nil {
		t.Fatal("an unreadable cluster must block --purge")
	}
}
