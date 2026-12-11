package cluster

import (
	"reflect"
	"testing"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func scaleOutTestTopology(enterprise bool) *topology.ClusterTopology {
	topo := &topology.ClusterTopology{ServiceCode: "svc", Path: "/arcus", ZooKeeper: "zk:2181", Servers: []topology.CacheServer{{Address: "old:11211"}}}
	if enterprise {
		topo.Servers[0].Group = &topology.GroupInfo{Name: "g1", Role: "master", Port: 33533}
	}
	return topo
}

func scaleOutTestGroup(name, master, slave string) []topology.CacheServer {
	servers := []topology.CacheServer{{Address: master, Group: &topology.GroupInfo{Name: name, Role: "master", Port: 33533}}}
	if slave != "" {
		servers = append(servers, topology.CacheServer{Address: slave, Group: &topology.GroupInfo{Name: name, Role: "slave", Port: 33533}})
	}
	return servers
}

func TestPlanScaleOut(t *testing.T) {
	ce, ee := scaleOutTestTopology(false), scaleOutTestTopology(true)
	g2 := scaleOutTestGroup("g2", "new-m:11211", "new-s:11211")
	for _, tt := range []struct {
		name     string
		topo     *topology.ClusterTopology
		servers  []topology.CacheServer
		wantName []string
		wantSkip []bool
		wantErr  bool
	}{
		{"new nodes", ce, []topology.CacheServer{{Address: "a:11211"}, {Address: "b:11211"}}, []string{"a:11211", "b:11211"}, []bool{false, false}, false},
		{"retry saved node", ce, []topology.CacheServer{{Address: "old:11211", Config: &topology.CacheConfig{}}, {Address: "a:11211"}}, []string{"old:11211", "a:11211"}, []bool{true, false}, false},
		{"changed config", ce, []topology.CacheServer{{Address: "old:11211", Config: &topology.CacheConfig{Options: "-m 128"}}}, nil, nil, true},
		{"master before slave", ee, []topology.CacheServer{g2[1], g2[0]}, []string{"group g2"}, []bool{false}, false},
		{"retry saved group", ee, ee.Servers, []string{"group g1"}, []bool{true}, false},
		{"extend existing group", ee, append(append([]topology.CacheServer(nil), ee.Servers...), topology.CacheServer{Address: "new:11211", Group: &topology.GroupInfo{Name: "g1", Role: "slave", Port: 33533}}), nil, nil, true},
		{"reuse address in other group", ee, scaleOutTestGroup("g2", "old:11211", ""), nil, nil, true},
		{"change existing group", ee, scaleOutTestGroup("g1", "new:11211", ""), nil, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			edition, _ := tt.topo.Edition()
			units, err := planScaleOut(tt.topo, &topology.ClusterScaleOut{Servers: tt.servers}, edition)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			var names []string
			var skipped []bool
			for _, unit := range units {
				names = append(names, unit.Name)
				skipped = append(skipped, unit.AlreadyAdded)
				if edition == topology.EnterpriseEdition && !unit.Servers[0].IsMaster() {
					t.Fatal("master must be first")
				}
			}
			if !reflect.DeepEqual(names, tt.wantName) || !reflect.DeepEqual(skipped, tt.wantSkip) {
				t.Fatalf("units names=%v skip=%v", names, skipped)
			}
		})
	}
}

func TestScaleOutVersion(t *testing.T) {
	topo := scaleOutTestTopology(false)
	topo.Servers = append(topo.Servers, topology.CacheServer{Address: "other:11211"})
	for _, tt := range []struct {
		name     string
		versions map[string]string
		wantErr  bool
	}{
		{"uniform", map[string]string{"old:11211": "1.16.1", "other:11211": "1.16.1"}, false},
		{"extra version after partial save", map[string]string{"old:11211": "1.16.1", "other:11211": "1.16.1", "pending:11211": "1.16.2"}, false},
		{"mixed", map[string]string{"old:11211": "1.16.1", "other:11211": "1.16.2"}, true},
		{"missing", map[string]string{"old:11211": "1.16.1"}, true},
		{"wrong edition", map[string]string{"old:11211": "0.12.1-E", "other:11211": "0.12.1-E"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scaleOutVersion(&store.ClusterMeta{NodeVersions: tt.versions}, topo, topology.CommunityEdition)
			if (err != nil) != tt.wantErr || (err == nil && got != "1.16.1") {
				t.Fatalf("version=%s err=%v", got, err)
			}
		})
	}
}

func TestScaleOutMembershipReason(t *testing.T) {
	servers := scaleOutTestGroup("g2", "m:11211", "s:11211")
	for _, tt := range []struct {
		name      string
		list      cacheList
		wantReady bool
	}{
		{"unregistered", cacheList{Unregistered: true}, false},
		{"missing", cacheList{Nodes: map[string]cacheNode{}}, false},
		{"wrong role", cacheList{Nodes: map[string]cacheNode{"m:11211": {Group: "g2", Role: "slave"}}}, false},
		{"wrong group", cacheList{Nodes: map[string]cacheNode{"m:11211": {Group: "g1", Role: "master"}}}, false},
		{"ready", cacheList{Nodes: map[string]cacheNode{"m:11211": {Group: "g2", Role: "master"}, "s:11211": {Group: "g2", Role: "slave"}}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := scaleOutMembershipReason(tt.list, servers, topology.EnterpriseEdition); (got == "") != tt.wantReady {
				t.Fatalf("reason=%q ready=%v", got, tt.wantReady)
			}
		})
	}
}

func TestScaleOutZNodes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		edition topology.ClusterEdition
		servers []topology.CacheServer
		want    []string
	}{
		{"community", topology.CommunityEdition, []topology.CacheServer{{Address: "new:11211"}},
			[]string{"/arcus/cache_server_mapping/new:11211/svc"}},
		{"enterprise", topology.EnterpriseEdition, scaleOutTestGroup("g2", "m:11211", "s:11211"),
			[]string{"/arcus_repl/cache_server_mapping/m:11211/svc^g2^m:33533", "/arcus_repl/cache_server_mapping/s:11211/svc^g2^s:33533", "/arcus_repl/group_list/svc/g2"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			topo := scaleOutTestTopology(tt.edition == topology.EnterpriseEdition)
			got := scaleOutZNodes(topo, tt.edition, scaleOutUnit{Servers: tt.servers})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
