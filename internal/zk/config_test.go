package zk

import (
	"maps"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestMergeServerConfigs(t *testing.T) {
	topo := &topology.ZKTopology{
		Name: "test-ensemble",
		Path: "/opt/zookeeper",
		GlobalConfig: topology.ZKConfig{
			Properties: map[string]string{"autopurge.snapRetainCount": "5"},
		},
		Servers: []topology.ZKServer{
			{
				MyID: 1,
				Config: &topology.ZKConfig{
					Properties: map[string]string{
						"autopurge.snapRetainCount": "10",
						"autopurge.purgeInterval":   "1",
					},
				},
			},
			{MyID: 2},
		},
	}

	mergeServerConfigs(topo)

	tests := []struct {
		name string
		got  map[string]string
		want map[string]string
	}{
		{
			name: "server with overrides",
			got:  topo.Servers[0].Config.Properties,
			want: map[string]string{"autopurge.snapRetainCount": "10", "autopurge.purgeInterval": "1"},
		},
		{
			name: "server with defaults",
			got:  topo.Servers[1].Config.Properties,
			want: map[string]string{"autopurge.snapRetainCount": "5"},
		},
		{
			name: "stored global properties",
			got:  topo.GlobalConfig.Properties,
			want: map[string]string{"autopurge.snapRetainCount": "5"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if !maps.Equal(test.got, test.want) {
				t.Errorf("properties = %v, want %v", test.got, test.want)
			}
		})
	}
}

func TestBuildDynamicConfig(t *testing.T) {
	topo := &topology.ZKTopology{
		Servers: []topology.ZKServer{
			{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
			{MyID: 2, Address: "10.0.0.2:2181:2888:3888"},
		},
	}

	want := "server.1=10.0.0.1:2888:3888;2181\n" +
		"server.2=10.0.0.2:2888:3888;2181\n"
	if got := buildDynamicConfig(topo); got != want {
		t.Errorf("buildDynamicConfig() = %q, want %q", got, want)
	}
}

func TestBuildJoinerDynamicConfig(t *testing.T) {
	membership := membershipSnapshot{
		ServerLines: []string{
			"server.1=10.0.0.1:2888:3888:participant;0.0.0.0:2181",
			"server.2=10.0.0.2:2888:3888;2181",
		},
	}
	joiner := topology.ZKServer{MyID: 3, Address: "10.0.0.3:2181:2888:3888"}

	want := "server.1=10.0.0.1:2888:3888:participant;0.0.0.0:2181\n" +
		"server.2=10.0.0.2:2888:3888;2181\n" +
		"server.3=10.0.0.3:2888:3888;2181\n"
	if got := buildJoinerDynamicConfig(membership, joiner); got != want {
		t.Errorf("buildJoinerDynamicConfig() = %q, want %q", got, want)
	}
}
