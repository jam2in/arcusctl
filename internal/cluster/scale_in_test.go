package cluster

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
)

// The installation is removed only when no remaining cache node uses it,
// and never on an unreachable host.
func TestRecordRemovedTargetsAndPurge(t *testing.T) {
	previous := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = previous })

	raw := []byte(`servicecode: svc
path: /arcus
zookeeper: zk:2181
servers:
  - address: a:1
  - address: a:2
  - address: b:1
`)
	versions := map[string]string{"a:1": "1.2", "a:2": "1.2", "b:1": "1.2"}
	if err := store.SaveCluster("svc", versions, raw); err != nil {
		t.Fatal(err)
	}
	meta, topo, edition, err := loadCluster("svc")
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("SSH_STATUS", "1")
	t.Setenv("SSH_LOG", filepath.Join(bin, "calls"))
	script := "#!/bin/sh\necho \"$@\" >> \"$SSH_LOG\"\nexit \"$SSH_STATUS\"\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	one, err := selectScaleInTargets(topo, edition, []string{"a:1"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := purgeUnusedInstallations(topo, meta.NodeVersions, one); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(os.Getenv("SSH_LOG")); !os.IsNotExist(err) {
		t.Fatal("unexpected purge of an installation used by a:2")
	}

	both, err := selectScaleInTargets(topo, edition, []string{"a:1", "a:2"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	both.Unreachable = map[string]bool{"a": true}
	if err := purgeUnusedInstallations(topo, meta.NodeVersions, both); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(os.Getenv("SSH_LOG")); !os.IsNotExist(err) {
		t.Fatal("unexpected purge of an unreachable installation")
	}
	both.Unreachable = nil
	if err := purgeUnusedInstallations(topo, meta.NodeVersions, both); err == nil {
		t.Fatal("expected the last user to attempt purge")
	}

	if err := recordRemovedTargets(topo, both); err != nil {
		t.Fatal(err)
	}
	meta, topo, _, err = loadCluster("svc")
	if err != nil {
		t.Fatal(err)
	}
	if len(topo.Servers) != 1 || topo.Servers[0].Address != "b:1" ||
		len(meta.NodeVersions) != 1 {
		t.Fatalf("unexpected remaining nodes: %+v versions=%v", topo.Servers, meta.NodeVersions)
	}
}
