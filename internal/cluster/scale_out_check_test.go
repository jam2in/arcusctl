package cluster

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func scaleOutTestTopology(enterprise bool) *topology.ClusterTopology {
	topo := &topology.ClusterTopology{
		ServiceCode: "svc",
		Path:        "/arcus",
		ZooKeeper:   "zk:2181",
		Servers:     []topology.CacheServer{{Address: "old:11211"}},
	}
	if enterprise {
		topo.Servers[0].Group = &topology.GroupInfo{Name: "g1", Role: "master", Port: 33533}
	}
	return topo
}

func scaleOutTestGroup(name, master, slave string) []topology.CacheServer {
	servers := []topology.CacheServer{grouped(master, name, "master")}
	if slave != "" {
		servers = append(servers, grouped(slave, name, "slave"))
	}
	for i := range servers {
		servers[i].Group.Port = 33533
	}
	return servers
}

func requireScaleOutError(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("error = %v, want %q", err, want)
	}
}

func TestSelectScaleOutTargets(t *testing.T) {
	ce, ee := scaleOutTestTopology(false), scaleOutTestTopology(true)
	g2 := scaleOutTestGroup("g2", "new-m:11211", "new-s:11211")
	tests := []struct {
		name    string
		topo    *topology.ClusterTopology
		joining []topology.CacheServer
		want    scaleOutPlan
		wantErr string
	}{
		{
			name: "new and already added cache nodes in one input",
			topo: ce,
			joining: []topology.CacheServer{
				{Address: "old:11211", Config: &topology.CacheConfig{}},
				{Address: "a:11211"},
			},
			want: scaleOutPlan{
				Targets: []scaleOutTarget{{
					Name:    "a:11211",
					Servers: []topology.CacheServer{{Address: "a:11211"}},
				}},
				AlreadyAdded: []string{"old:11211"},
			},
		},
		{
			name:    "master is added before slave",
			topo:    ee,
			joining: []topology.CacheServer{g2[1], g2[0]},
			want: scaleOutPlan{
				Targets: []scaleOutTarget{{Name: "g2", Servers: g2}},
			},
		},
		{
			name:    "completed rerun has no targets",
			topo:    ee,
			joining: ee.Servers,
			want:    scaleOutPlan{AlreadyAdded: []string{"g1"}},
		},
		{
			name:    "new cache node in an existing group",
			topo:    ee,
			joining: []topology.CacheServer{grouped("new-s:11211", "g1", "slave")},
			wantErr: "already exists",
		},
		{
			name:    "slave added to an existing master-only group",
			topo:    ee,
			joining: []topology.CacheServer{ee.Servers[0], grouped("new-s:11211", "g1", "slave")},
			wantErr: "already exists",
		},
		{
			name:    "new group with an existing cache node",
			topo:    ee,
			joining: []topology.CacheServer{grouped("old:11211", "g9", "master")},
			wantErr: "already in Arcus cluster",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			edition, _ := tt.topo.Edition()
			got, err := selectScaleOutTargets(tt.topo, edition, tt.joining)
			requireScaleOutError(t, err, tt.wantErr)
			if err != nil {
				return
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("plan = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestCurrentClusterVersion(t *testing.T) {
	topo := scaleOutTestTopology(false)
	topo.Servers = append(topo.Servers, topology.CacheServer{Address: "other:11211"})
	for _, tt := range []struct {
		name     string
		versions map[string]string
		wantErr  bool
	}{
		{"uniform", map[string]string{"old:11211": "1.16.1", "other:11211": "1.16.1"}, false},
		{"extra version after partial save", map[string]string{
			"old:11211":     "1.16.1",
			"other:11211":   "1.16.1",
			"pending:11211": "1.16.2",
		}, false},
		{"mixed", map[string]string{"old:11211": "1.16.1", "other:11211": "1.16.2"}, true},
		{"missing", map[string]string{"old:11211": "1.16.1"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			meta := &store.ClusterMeta{NodeVersions: tt.versions}
			got, err := currentClusterVersion(meta, topo)
			if (err != nil) != tt.wantErr || (err == nil && got != "1.16.1") {
				t.Fatalf("version=%s err=%v", got, err)
			}
		})
	}
}

func TestNotJoinedReason(t *testing.T) {
	servers := scaleOutTestGroup("g2", "m:11211", "s:11211")
	for _, tt := range []struct {
		name      string
		list      cacheList
		wantReady bool
	}{
		{"unregistered", cacheList{Unregistered: true}, false},
		{"missing", cacheList{Nodes: map[string]cacheNode{}}, false},
		{"ready", cacheList{Nodes: map[string]cacheNode{
			"m:11211": {Group: "g2", Role: "master"},
			"s:11211": {Group: "g2", Role: "slave"},
		}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := notJoinedReason(tt.list, servers)
			if (got == "") != tt.wantReady {
				t.Fatalf("reason=%q ready=%v", got, tt.wantReady)
			}
		})
	}
}

func TestJoiningZNodes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		edition topology.ClusterEdition
		servers []topology.CacheServer
		want    []string
	}{
		{"community", topology.CommunityEdition, []topology.CacheServer{{Address: "new:11211"}},
			[]string{"/arcus/cache_server_mapping/new:11211/svc"}},
		{"enterprise", topology.EnterpriseEdition, scaleOutTestGroup("g2", "m:11211", "s:11211"),
			[]string{
				"/arcus_repl/cache_server_mapping/m:11211/svc^g2^m:33533",
				"/arcus_repl/cache_server_mapping/s:11211/svc^g2^s:33533",
				"/arcus_repl/group_list/svc/g2",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			topo := scaleOutTestTopology(tt.edition == topology.EnterpriseEdition)
			got := joiningZNodes(topo, tt.edition, scaleOutTarget{Name: "g2", Servers: tt.servers})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
