package cluster

import (
	"slices"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestParseCacheNode(t *testing.T) {
	tests := []struct {
		name    string
		node    string
		edition topology.ClusterEdition
		want    cacheNode
		wantErr bool
	}{
		{
			name:    "community",
			node:    "192.0.2.21:11211-cache01",
			edition: topology.CommunityEdition,
			want: cacheNode{
				IPAddress:       "192.0.2.21:11211",
				HostnameAddress: "cache01:11211",
			},
		},
		{
			name:    "host name containing a hyphen",
			node:    "192.0.2.21:11211-cache-01.example.com",
			edition: topology.CommunityEdition,
			want: cacheNode{
				IPAddress:       "192.0.2.21:11211",
				HostnameAddress: "cache-01.example.com:11211",
			},
		},
		{
			name:    "no host name",
			node:    "192.0.2.21:11211",
			edition: topology.CommunityEdition,
			want:    cacheNode{IPAddress: "192.0.2.21:11211"},
		},
		{
			name:    "enterprise master",
			node:    "g1^M^192.0.2.21:11211-cache01",
			edition: topology.EnterpriseEdition,
			want: cacheNode{
				IPAddress:       "192.0.2.21:11211",
				HostnameAddress: "cache01:11211",
				Group:           "g1",
				Role:            "master",
			},
		},
		{
			name:    "enterprise slave",
			node:    "g1^S^192.0.2.22:11211-cache02",
			edition: topology.EnterpriseEdition,
			want: cacheNode{
				IPAddress:       "192.0.2.22:11211",
				HostnameAddress: "cache02:11211",
				Group:           "g1",
				Role:            "slave",
			},
		},
		{
			name:    "invalid enterprise role",
			node:    "g1^X^192.0.2.21:11211-cache01",
			edition: topology.EnterpriseEdition,
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseCacheNode(test.node, test.edition)
			if (err != nil) != test.wantErr {
				t.Fatalf("parseCacheNode(%q) error = %v, wantErr %t",
					test.node, err, test.wantErr)
			}
			if err != nil {
				return
			}
			if got != test.want {
				t.Errorf("parseCacheNode(%q) = %+v, want %+v",
					test.node, got, test.want)
			}
		})
	}
}

func TestCacheListAdd(t *testing.T) {
	cache01 := cacheNode{IPAddress: "192.0.2.21:11211", HostnameAddress: "cache01:11211"}
	cache02 := cacheNode{IPAddress: "192.0.2.22:11211", HostnameAddress: "cache02:11211", Group: "g1", Role: "slave"}
	noName := cacheNode{IPAddress: "192.0.2.23:11211"}

	var list cacheList
	for _, node := range []cacheNode{cache01, cache02, noName} {
		list.add(node)
	}

	tests := []struct {
		address string
		want    cacheNode
		wantOK  bool
	}{
		{"192.0.2.21:11211", cache01, true},
		{"cache01:11211", cache01, true},
		{"cache02:11211", cache02, true},
		{"192.0.2.23:11211", noName, true},
		{"cache01:11212", cacheNode{}, false},
		{"192.0.2.29:11211", cacheNode{}, false},
	}
	for _, test := range tests {
		got, ok := list.Nodes[test.address]
		if ok != test.wantOK || got != test.want {
			t.Errorf("Nodes[%q] = %+v, %t; want %+v, %t",
				test.address, got, ok, test.want, test.wantOK)
		}
	}

	unique := list.uniqueNodes()
	slices.SortFunc(unique, func(a, b cacheNode) int {
		return strings.Compare(a.IPAddress, b.IPAddress)
	})
	if want := []cacheNode{cache01, cache02, noName}; !slices.Equal(unique, want) {
		t.Errorf("uniqueNodes() = %+v, want %+v", unique, want)
	}
}

func TestNormalizeZooKeeperAddress(t *testing.T) {
	tests := []struct {
		name    string
		address string
		want    string
	}{
		{name: "different order maps to the same ensemble", address: "192.0.2.12:2181,192.0.2.11:2181", want: "192.0.2.11:2181,192.0.2.12:2181"},
		{name: "spaces around servers are trimmed", address: " 192.0.2.12:2181 , 192.0.2.11:2181", want: "192.0.2.11:2181,192.0.2.12:2181"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeZooKeeperAddress(test.address); got != test.want {
				t.Errorf("normalizeZooKeeperAddress(%q) = %q, want %q", test.address, got, test.want)
			}
		})
	}
}
