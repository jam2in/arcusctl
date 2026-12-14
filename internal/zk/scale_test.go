package zk

import (
	"slices"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestServiceCodesUsing(t *testing.T) {
	zooKeeperByServiceCode := map[string]string{
		"svc-a": "10.0.0.1:2181,10.0.0.2:2181",
		"svc-b": "10.0.0.3:2181, 10.0.0.4:2181",
		"svc-c": "10.0.0.5:2181",
	}

	serversOf := func(addresses ...string) []topology.ZKServer {
		var servers []topology.ZKServer
		for i, address := range addresses {
			servers = append(servers, topology.ZKServer{MyID: i + 1, Address: address})
		}
		return servers
	}

	tests := []struct {
		name    string
		servers []topology.ZKServer
		want    []string
	}{
		{
			name:    "one cluster uses the server",
			servers: serversOf("10.0.0.1:2181:2888:3888"),
			want:    []string{"svc-a"},
		},
		{
			name:    "an address after a space matches",
			servers: serversOf("10.0.0.4:2181:2888:3888"),
			want:    []string{"svc-b"},
		},
		{
			name:    "several clusters use the servers",
			servers: serversOf("10.0.0.5:2181:2888:3888", "10.0.0.2:2181:2888:3888"),
			want:    []string{"svc-a", "svc-c"},
		},
		{
			name:    "a different client port does not match",
			servers: serversOf("10.0.0.1:2182:2888:3888"),
			want:    nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := serviceCodesUsing(zooKeeperByServiceCode, tt.servers)
			if !slices.Equal(got, tt.want) {
				t.Errorf("serviceCodesUsing() = %v, want %v", got, tt.want)
			}
		})
	}
}
