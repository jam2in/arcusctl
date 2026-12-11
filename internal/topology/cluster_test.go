package topology

import (
	"strings"
	"testing"
)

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

func TestClusterTopology_ValidatePort(t *testing.T) {
	tests := []struct {
		name    string
		address string
		wantErr bool
	}{
		{name: "valid", address: "10.0.0.1:11211"},
		{name: "max", address: "10.0.0.1:65535"},
		{name: "missing port", address: "10.0.0.1", wantErr: true},
		{name: "not a number", address: "10.0.0.1:abc", wantErr: true},
		{name: "zero", address: "10.0.0.1:0", wantErr: true},
		{name: "too large", address: "10.0.0.1:65536", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &ClusterTopology{
				ServiceCode: "svc",
				Path:        "/arcus",
				ZooKeeper:   "zk:2181",
				Servers:     []CacheServer{{Address: test.address}},
			}

			if err := topo.Validate(); (err != nil) != test.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestClusterScaleOut_Validate(t *testing.T) {
	master := CacheServer{Address: "10.0.0.1:11211", Group: &GroupInfo{Name: "g2", Role: "master", Port: 33533}}
	slave := CacheServer{Address: "10.0.0.2:11211", Group: &GroupInfo{Name: "g2", Role: "slave", Port: 33533}}

	tests := []struct {
		name    string
		servers []CacheServer
		wantErr string
	}{
		{
			name:    "community",
			servers: []CacheServer{{Address: "10.0.0.1:11211"}, {Address: "10.0.0.2:11211"}},
		},
		{
			name:    "enterprise",
			servers: []CacheServer{slave, master},
		},
		{
			name:    "no servers",
			wantErr: "no cache nodes defined",
		},
		{
			name:    "duplicate address",
			servers: []CacheServer{{Address: "10.0.0.1:11211"}, {Address: "10.0.0.1:11211"}},
			wantErr: "duplicate address: 10.0.0.1:11211",
		},
		{
			name:    "mixed editions",
			servers: []CacheServer{master, {Address: "10.0.0.3:11211"}},
			wantErr: "cannot be mixed",
		},
		{
			name:    "slave without master",
			servers: []CacheServer{slave},
			wantErr: "must have exactly 1 master",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &ClusterScaleOut{Servers: test.servers}
			err := topo.Validate()
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("Validate() error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}
