package cluster

import (
	"slices"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestInstallPathsOnHost(t *testing.T) {
	topo := &topology.ClusterTopology{
		Path: "/arcus",
		Servers: []topology.CacheServer{
			{Address: "h1:1"}, {Address: "h1:2"}, {Address: "h1:3"}, {Address: "h2:1"},
		},
	}
	nodeVersions := map[string]string{"h1:1": "1.16.1", "h1:2": "1.16.2", "h1:3": "1.16.1", "h2:1": "1.16.1"}

	tests := []struct {
		host string
		want []string
	}{
		{"h1", []string{"/arcus/1.16.1", "/arcus/1.16.2"}},
		{"h2", []string{"/arcus/1.16.1"}},
		{"h3", nil},
	}

	for _, test := range tests {
		if got := currentInstallPathOnHost(topo, nodeVersions, test.host); !slices.Equal(got, test.want) {
			t.Errorf("currentInstallPathOnHost(%q) = %v, want %v", test.host, got, test.want)
		}
	}
}
