package cluster

import (
	"slices"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestSelectScaleInTargets(t *testing.T) {
	community := &topology.ClusterTopology{Servers: []topology.CacheServer{{Address: "a:1"}, {Address: "b:1"}, {Address: "c:1"}}}
	enterprise := &topology.ClusterTopology{Servers: []topology.CacheServer{
		grouped("a:1", "g1", "master"), grouped("b:1", "g1", "slave"),
		grouped("c:1", "g2", "master"), grouped("d:1", "g3", "master"),
	}}
	tests := []struct {
		name                string
		topo                *topology.ClusterTopology
		edition             topology.ClusterEdition
		nodes, groups, want []string
		fail                bool
	}{
		{name: "ordered nodes", topo: community, edition: topology.CommunityEdition, nodes: []string{"c:1", "a:1"}, want: []string{"c:1", "a:1"}},
		{name: "ordered groups slave first", topo: enterprise, edition: topology.EnterpriseEdition, groups: []string{"g2", "g1"}, want: []string{"c:1", "b:1", "a:1"}},
		{name: "no target", topo: community, edition: topology.CommunityEdition, fail: true},
		{name: "empty target", topo: community, edition: topology.CommunityEdition, nodes: []string{""}, fail: true},
		{name: "all nodes", topo: community, edition: topology.CommunityEdition, nodes: []string{"a:1", "b:1", "c:1"}, fail: true},
		{name: "all groups", topo: enterprise, edition: topology.EnterpriseEdition, groups: []string{"g1", "g2", "g3"}, fail: true},
		{name: "duplicate node", topo: community, edition: topology.CommunityEdition, nodes: []string{"a:1", "a:1"}, fail: true},
		{name: "duplicate group", topo: enterprise, edition: topology.EnterpriseEdition, groups: []string{"g1", "g1"}, fail: true},
		{name: "unknown node", topo: community, edition: topology.CommunityEdition, nodes: []string{"missing:1"}, fail: true},
		{name: "unknown group", topo: enterprise, edition: topology.EnterpriseEdition, groups: []string{"missing"}, fail: true},
		{name: "community group", topo: community, edition: topology.CommunityEdition, groups: []string{"g1"}, fail: true},
		{name: "enterprise node", topo: enterprise, edition: topology.EnterpriseEdition, nodes: []string{"a:1"}, fail: true},
		{name: "mixed flags", topo: community, edition: topology.CommunityEdition, nodes: []string{"a:1"}, groups: []string{"g1"}, fail: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targets, err := selectScaleInTargets(tt.topo, tt.edition, tt.nodes, tt.groups)
			if (err != nil) != tt.fail {
				t.Fatalf("error = %v, want failure %v", err, tt.fail)
			}
			var got []string
			for _, target := range targets {
				got = append(got, addresses(target.Servers)...)
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("targets = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLiveSlaveFirst(t *testing.T) {
	servers := []topology.CacheServer{grouped("a:1", "g1", "slave"), grouped("b:1", "g1", "master")}
	tests := []struct {
		name  string
		nodes map[string]cacheNode
		want  []string
	}{
		{name: "roles as in topology", nodes: map[string]cacheNode{"a:1": {Role: "slave"}, "b:1": {Role: "master"}}, want: []string{"a:1", "b:1"}},
		{name: "after failover", nodes: map[string]cacheNode{"a:1": {Role: "master"}, "b:1": {Role: "slave"}}, want: []string{"b:1", "a:1"}},
		{name: "missing from cache_list first", nodes: map[string]cacheNode{"a:1": {Role: "master"}}, want: []string{"b:1", "a:1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := liveSlaveFirst(servers, cacheList{Nodes: tt.nodes})
			if !slices.Equal(addresses(got), tt.want) {
				t.Fatalf("order = %v, want %v", addresses(got), tt.want)
			}
		})
	}
	if servers[0].Address != "a:1" {
		t.Fatal("input modified")
	}
}
