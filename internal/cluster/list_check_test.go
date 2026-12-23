package cluster

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func TestSummarizeCluster(t *testing.T) {
	const (
		first  = "192.0.2.21:11211"
		second = "192.0.2.22:11211"
		third  = "192.0.2.23:11211"
		extra  = "192.0.2.29:11211"
	)

	meta := &store.ClusterMeta{
		ServiceCode: "test",
		DeployedAt:  time.Date(2026, 9, 1, 18, 30, 31, 0, time.UTC),
	}

	communityServers := []topology.CacheServer{
		{Address: first}, {Address: second}, {Address: third},
	}
	enterpriseServers := []topology.CacheServer{
		{Address: first, Group: &topology.GroupInfo{Name: "g1", Role: "master"}},
		{Address: second, Group: &topology.GroupInfo{Name: "g1", Role: "slave"}},
		{Address: third, Group: &topology.GroupInfo{Name: "g2", Role: "master"}},
	}

	summary := func(edition, nodes, groups string) clusterSummary {
		return clusterSummary{
			ServiceCode: "test",
			Edition:     edition,
			Nodes:       nodes,
			Groups:      groups,
			DeployedAt:  "2026-09-01 18:30:31",
		}
	}

	cacheListErr := errors.New("connect to ZooKeeper 192.0.2.11:2181")

	tests := []struct {
		name         string
		servers      []topology.CacheServer
		edition      topology.ClusterEdition
		list         cacheList
		cacheListErr error
		want         clusterSummary
		wantMessages []string
	}{
		{
			name:    "community: stopped nodes lower the joined count",
			servers: communityServers,
			edition: topology.CommunityEdition,
			list: cacheList{Nodes: map[string]cacheNode{
				first: {IPAddress: first}, second: {IPAddress: second},
			}},
			want: summary("community", "2/3", "-"),
		},
		{
			name:    "community: undeclared node is not counted and is warned",
			servers: communityServers,
			edition: topology.CommunityEdition,
			list: cacheList{Nodes: map[string]cacheNode{
				first: {IPAddress: first}, extra: {IPAddress: extra},
			}},
			want: summary("community", "1/3", "-"),
			wantMessages: []string{
				extra + ": joined in cache_list but not in the stored topology",
			},
		},
		{
			name:         "community: service code missing in cache_list",
			servers:      communityServers,
			edition:      topology.CommunityEdition,
			list:         cacheList{Unregistered: true},
			want:         summary("community", "0/3", "-"),
			wantMessages: []string{"not registered in cache_list"},
		},
		{
			name:    "enterprise: a group with no joined node is not counted",
			servers: enterpriseServers,
			edition: topology.EnterpriseEdition,
			list: cacheList{Nodes: map[string]cacheNode{
				first:  {IPAddress: first, Group: "g1", Role: "master"},
				second: {IPAddress: second, Group: "g1", Role: "slave"},
			}},
			want: summary("enterprise", "2/3", "1/2"),
		},
		{
			name:         "enterprise: unreadable cache_list leaves joined counts unknown",
			servers:      enterpriseServers,
			edition:      topology.EnterpriseEdition,
			cacheListErr: cacheListErr,
			want:         summary("enterprise", "unknown/3", "unknown/2"),
			wantMessages: []string{cacheListErr.Error()},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &topology.ClusterTopology{ServiceCode: "test", Servers: test.servers}
			got, messages := summarizeCluster(meta, topo, test.edition, test.list, test.cacheListErr)
			if got != test.want {
				t.Errorf("summary = %+v, want %+v", got, test.want)
			}
			if !slices.Equal(messages, test.wantMessages) {
				t.Errorf("messages = %q, want %q", messages, test.wantMessages)
			}
		})
	}
}

func TestNotDeployedServiceWarnings(t *testing.T) {
	deployed := map[string]bool{"test-community": true}
	registered := []registeredService{
		{ServiceCode: "legacy-svc", Edition: topology.EnterpriseEdition, Joined: 4},
		{ServiceCode: "test-community", Edition: topology.CommunityEdition, Joined: 3},
	}

	got := notDeployedServiceWarnings("192.0.2.11:2181", registered, deployed)

	want := []serviceWarning{
		{ServiceCode: "legacy-svc", Messages: []string{
			"registered in ZooKeeper 192.0.2.11:2181 (edition: enterprise, joined: 4) " +
				"but not deployed by arcusctl on this machine",
		}},
	}
	if !slices.EqualFunc(got, want, func(a, b serviceWarning) bool {
		return a.ServiceCode == b.ServiceCode && slices.Equal(a.Messages, b.Messages)
	}) {
		t.Errorf("warnings = %+v, want %+v", got, want)
	}
}
