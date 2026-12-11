package topology

import "testing"

func TestClusterTopology_GroupCount(t *testing.T) {
	tests := []struct {
		name    string
		servers []CacheServer
		want    int
	}{
		{
			name: "no groups",
			servers: []CacheServer{
				{Address: "10.0.0.1:11211"},
				{Address: "10.0.0.2:11211"},
			},
			want: 0,
		},
		{
			name: "duplicate group names are counted once",
			servers: []CacheServer{
				{Address: "10.0.0.1:11211", Group: &GroupInfo{Name: "g1", Role: "master", Port: 22322}},
				{Address: "10.0.0.2:11211", Group: &GroupInfo{Name: "g1", Role: "slave", Port: 22322}},
			},
			want: 1,
		},
		{
			name: "multiple groups",
			servers: []CacheServer{
				{Address: "10.0.0.1:11211", Group: &GroupInfo{Name: "g1", Role: "master"}},
				{Address: "10.0.0.2:11211", Group: &GroupInfo{Name: "g1", Role: "slave"}},
				{Address: "10.0.0.3:11211", Group: &GroupInfo{Name: "g2", Role: "master"}},
				{Address: "10.0.0.4:11211", Group: &GroupInfo{Name: "g2", Role: "slave"}},
			},
			want: 2,
		},
		{
			name: "multiple groups only masters",
			servers: []CacheServer{
				{Address: "10.0.0.1:11211", Group: &GroupInfo{Name: "g1", Role: "master"}},
				{Address: "10.0.0.2:11211", Group: &GroupInfo{Name: "g2", Role: "master"}},
				{Address: "10.0.0.3:11211", Group: &GroupInfo{Name: "g3", Role: "master"}},
			},
			want: 3,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &ClusterTopology{Servers: test.servers}

			if got := topo.GroupCount(); got != test.want {
				t.Errorf("GroupCount() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestClusterTopologyValidate(t *testing.T) {
	group := func(name string) *GroupInfo { return &GroupInfo{Name: name, Role: "master", Port: 33533} }
	for _, tt := range []struct {
		name    string
		server  CacheServer
		wantErr bool
	}{
		{"community", CacheServer{Address: "host:11211"}, false},
		{"enterprise", CacheServer{Address: "host:11211", Group: group("g1")}, false},
		{"missing port", CacheServer{Address: "host"}, true},
		{"port zero", CacheServer{Address: "host:0"}, true},
		{"port overflow", CacheServer{Address: "host:65536"}, true},
		{"leading zero port", CacheServer{Address: "host:011211"}, true},
		{"ssh option", CacheServer{Address: "-o:11211"}, true},
		{"shell host", CacheServer{Address: "$(whoami):11211"}, true},
		{"IPv6 unsupported", CacheServer{Address: "[::1]:11211"}, true},
		{"blank group", CacheServer{Address: "host:11211", Group: group(" ")}, true},
		{"group path", CacheServer{Address: "host:11211", Group: group("../g1")}, true},
		{"group separator", CacheServer{Address: "host:11211", Group: group("g^1")}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			topo := &ClusterTopology{ServiceCode: "svc", Path: "/arcus", ZooKeeper: "zk:2181", Servers: []CacheServer{tt.server}}
			err := topo.Validate()
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
