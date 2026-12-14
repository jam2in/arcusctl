package zk

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func TestRecordAddedServerFailure(t *testing.T) {
	previousHome := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = previousHome })

	topo := &topology.ZKTopology{Name: "test-ensemble"}
	server := topology.ZKServer{MyID: 2, Address: "192.0.2.2:2181:2888:3888"}
	membership, err := parseMembershipConfig("server.2=192.0.2.2:2888:3888:participant;2181\nversion=1")
	if err != nil {
		t.Fatal(err)
	}

	// Membership is confirmed, but the stored topology cannot be read.
	err = recordAddedServer(topo, server, membership)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected the original topology error, got %v", err)
	}
	for _, want := range []string{"myid=2", "joined the ensemble", "zk status test-ensemble", "topology.yaml", "full entry", "same YAML file"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("recovery message missing %q: %v", want, err)
		}
	}
	if len(topo.Servers) != 0 {
		t.Fatal("failed save changed the in-memory topology")
	}
}

func TestSaveAddedServer(t *testing.T) {
	const ensemble = "test-ensemble"
	previousHome := internal.Config.Home
	internal.Config.Home = t.TempDir()
	t.Cleanup(func() { internal.Config.Home = previousHome })

	input := `name: test-ensemble
path: /opt/zookeeper
servers:
  - myid: 1
    address: 192.0.2.1:2181:2888:3888
globalConfig:
  dataDir: /data/zookeeper
`
	if err := store.SaveZK(ensemble, "3.5.9", []byte(input)); err != nil {
		t.Fatal(err)
	}

	server := topology.ZKServer{
		MyID:    2,
		Address: "192.0.2.2:2181:2888:3888",
		Config:  &topology.ZKConfig{DataLogDir: "/data/logs", Properties: map[string]string{}},
	}
	if err := saveAddedServer(ensemble, server); err != nil {
		t.Fatalf("save new server: %v", err)
	}
	if err := saveAddedServer(ensemble, server); err != nil {
		t.Fatalf("save identical server again: %v", err)
	}

	conflict := server
	conflict.Config = &topology.ZKConfig{DataLogDir: "/data/other"}
	if err := saveAddedServer(ensemble, conflict); err == nil {
		t.Fatal("save with conflicting server config succeeded")
	}

	stored, err := store.LoadZKTopology(ensemble)
	if err != nil {
		t.Fatal(err)
	}
	want := []topology.ZKServer{
		{MyID: 1, Address: "192.0.2.1:2181:2888:3888"},
		{MyID: server.MyID, Address: server.Address, Config: &topology.ZKConfig{DataLogDir: "/data/logs"}},
	}
	if !reflect.DeepEqual(stored.Servers, want) {
		t.Errorf("stored servers = %+v, want %+v", stored.Servers, want)
	}
}

func TestCheckJoinerConfig(t *testing.T) {
	tests := []struct {
		name    string
		conf    confResult
		wantErr string
	}{
		{
			name: "matching server",
			conf: confResult{ServerID: 4, DataDir: "/data/zk4/version-2"},
		},
		{
			name:    "different server ID",
			conf:    confResult{ServerID: 5, DataDir: "/data/zk4/version-2"},
			wantErr: "serverId=5, want 4",
		},
		{
			name:    "different data directory",
			conf:    confResult{ServerID: 4, DataDir: "/data/zk5/version-2"},
			wantErr: "dataDir=",
		},
		{
			name:    "different snapshot directory version",
			conf:    confResult{ServerID: 4, DataDir: "/data/zk4/version-3"},
			wantErr: "dataDir=",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := checkJoinerConfig(test.conf, 4, "/data/zk4")
			if test.wantErr == "" {
				if err != nil {
					t.Errorf("checkJoinerConfig() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("checkJoinerConfig() error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}
