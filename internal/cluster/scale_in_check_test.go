package cluster

import (
	"slices"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestSelectScaleInTargets(t *testing.T) {
	community := &topology.ClusterTopology{ServiceCode: "ce", Servers: []topology.CacheServer{
		{Address: "h1:1"}, {Address: "h2:1"}, {Address: "h3:1"},
	}}
	enterprise := &topology.ClusterTopology{ServiceCode: "ee", Servers: []topology.CacheServer{
		grouped("h1:1", "g1", "master"), grouped("h2:1", "g1", "slave"),
		grouped("h3:1", "g2", "master"), grouped("h4:1", "g3", "master"),
	}}
	listed := func(roles map[string]string) cacheList {
		nodes := map[string]cacheNode{}
		for address, role := range roles {
			nodes[address] = cacheNode{IPAddress: address, Role: role}
		}
		return cacheList{Nodes: nodes}
	}
	allCommunity := listed(map[string]string{"h1:1": "", "h2:1": "", "h3:1": ""})
	allEnterprise := listed(map[string]string{
		"h1:1": "master", "h2:1": "slave",
		"h3:1": "master", "h4:1": "master",
	})

	tests := []struct {
		name          string
		topo          *topology.ClusterTopology
		edition       topology.ClusterEdition
		list          cacheList
		unreachable   map[string]bool
		nodes, groups []string

		wantErr     bool
		wantServers []string
		wantRemoved []string
	}{
		{
			name:        "nodes in the given order",
			topo:        community,
			edition:     topology.CommunityEdition,
			list:        allCommunity,
			nodes:       []string{"h3:1", "h1:1"},
			wantServers: []string{"h3:1", "h1:1"},
		},
		{
			name:        "groups in the given order",
			topo:        enterprise,
			edition:     topology.EnterpriseEdition,
			list:        allEnterprise,
			groups:      []string{"g2", "g1"},
			wantServers: []string{"h3:1", "h1:1", "h2:1"},
		},
		{
			name:        "node not in topology is already removed",
			topo:        community,
			edition:     topology.CommunityEdition,
			list:        allCommunity,
			nodes:       []string{"h9:1", "h1:1"},
			wantServers: []string{"h1:1"},
			wantRemoved: []string{"h9:1"},
		},
		{
			name:        "group not in topology is already removed",
			topo:        enterprise,
			edition:     topology.EnterpriseEdition,
			list:        allEnterprise,
			groups:      []string{"g9"},
			wantRemoved: []string{"g9"},
		},
		{
			name:        "unreachable and not in cache_list",
			topo:        community,
			edition:     topology.CommunityEdition,
			list:        listed(map[string]string{"h2:1": "", "h3:1": ""}),
			unreachable: map[string]bool{"h1": true},
			nodes:       []string{"h1:1"},
			wantServers: []string{"h1:1"},
		},
		{
			name:        "unreachable but still in cache_list",
			topo:        community,
			edition:     topology.CommunityEdition,
			list:        allCommunity,
			unreachable: map[string]bool{"h1": true},
			nodes:       []string{"h1:1"},
			wantErr:     true,
		},
		{
			name:    "every cache node",
			topo:    community,
			edition: topology.CommunityEdition,
			list:    allCommunity,
			nodes:   []string{"h1:1", "h2:1", "h3:1"},
			wantErr: true,
		},
		{
			name:    "every group",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			list:    allEnterprise,
			groups:  []string{"g1", "g2", "g3"},
			wantErr: true,
		},
		{
			name:    "duplicate node",
			topo:    community,
			edition: topology.CommunityEdition,
			list:    allCommunity,
			nodes:   []string{"h1:1", "h1:1"},
			wantErr: true,
		},
		{
			name:    "duplicate group",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			list:    allEnterprise,
			groups:  []string{"g2", "g2"},
			wantErr: true,
		},
		{
			name:    "group in community cluster",
			topo:    community,
			edition: topology.CommunityEdition,
			list:    allCommunity,
			groups:  []string{"g1"},
			wantErr: true,
		},
		{
			name:    "node in enterprise cluster",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			list:    allEnterprise,
			nodes:   []string{"h1:1"},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := selectScaleInTargets(tt.topo, tt.edition, tt.nodes, tt.groups)
			if err == nil {
				err = checkUnreachableNotListed(targetServers(plan.Targets), tt.list, tt.unreachable)
			}
			if (err != nil) != tt.wantErr {
				t.Fatalf("scale-in validation error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}

			got := addresses(targetServers(plan.Targets))
			if !slices.Equal(got, tt.wantServers) {
				t.Errorf("target cache nodes = %v, want %v", got, tt.wantServers)
			}
			if !slices.Equal(plan.AlreadyRemoved, tt.wantRemoved) {
				t.Errorf("AlreadyRemoved = %v, want %v", plan.AlreadyRemoved, tt.wantRemoved)
			}
		})
	}
}
