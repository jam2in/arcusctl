package zk

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestCheckEnsemble(t *testing.T) {
	servers := []topology.ZKServer{
		{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
		{MyID: 2, Address: "10.0.0.2:2181:2888:3888"},
		{MyID: 3, Address: "10.0.0.3:2181:2888:3888"},
	}
	members := map[int]member{
		1: {
			MyID: 1, Host: "10.0.0.1", QuorumPort: "2888", ElectionPort: "3888",
			ClientHost: "10.0.0.1",
			ClientPort: "2181",
		},
		2: {
			MyID: 2, Host: "10.0.0.2", QuorumPort: "2889", ElectionPort: "3888",
			ClientHost: "10.0.0.2",
			ClientPort: "2181",
		},
		4: {
			MyID: 4, Host: "10.0.0.4", QuorumPort: "2888", ElectionPort: "3888",
			ClientHost: "10.0.0.4",
			ClientPort: "2181",
		},
	}
	probes := []serverProbe{
		{
			MyID: 1, Address: "10.0.0.1:2181",
			Mntr: mntrResult{Version: "3.5.9", Mode: "leader", Connections: 3},
		},
		{
			MyID: 2, Address: "10.0.0.2:2181",
			Err: fmt.Errorf("dial tcp 10.0.0.2:2181: %w", errors.New("connection refused")),
		},
		{
			MyID: 3, Address: "10.0.0.3:2181",
			Mntr: mntrResult{Version: "3.5.9", Mode: "standalone", Connections: 0},
		},
	}
	wantServers := []serverStatus{
		{MyID: 1, Address: "10.0.0.1:2181", Version: "3.5.9", Mode: "leader", Connections: "3"},
		{MyID: 2, Address: "10.0.0.2:2181", Version: "-", Mode: "-", Connections: "-"},
		{MyID: 3, Address: "10.0.0.3:2181", Version: "3.5.9", Mode: "standalone", Connections: "0"},
	}

	tests := []struct {
		name                string
		members             map[int]member
		membershipErr       error
		wantHealthy         int
		wantMembershipFound bool
		wantWarnings        []serverWarning
	}{
		{
			name:                "membership found",
			members:             members,
			wantHealthy:         1,
			wantMembershipFound: true,
			wantWarnings: []serverWarning{
				{MyID: 2, Address: "10.0.0.2:2181", Messages: []string{
					"not responding (connection refused)",
					"address differs (topology=10.0.0.2:2181:2888:3888, actual=10.0.0.2:2181:2889:3888)",
				}},
				{MyID: 3, Address: "10.0.0.3:2181", Messages: []string{
					"not in ensemble membership",
				}},
				{MyID: 4, Address: "10.0.0.4:2181", Messages: []string{
					"in ensemble membership but not in the stored topology",
				}},
			},
		},
		{
			name:          "membership unavailable",
			membershipErr: errors.New("connect to ZooKeeper"),
			wantWarnings: []serverWarning{
				{MyID: 2, Address: "10.0.0.2:2181", Messages: []string{
					"not responding (connection refused)",
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := checkEnsemble(servers, tt.members, tt.membershipErr, probes)
			if !slices.Equal(got.Servers, wantServers) {
				t.Errorf("Servers = %+v, want %+v", got.Servers, wantServers)
			}
			if got.Healthy != tt.wantHealthy {
				t.Errorf("Healthy = %d, want %d", got.Healthy, tt.wantHealthy)
			}
			if got.MembershipFound != tt.wantMembershipFound {
				t.Errorf("MembershipFound = %t, want %t", got.MembershipFound, tt.wantMembershipFound)
			}
			if !reflect.DeepEqual(got.Warnings, tt.wantWarnings) {
				t.Errorf("Warnings = %+v, want %+v", got.Warnings, tt.wantWarnings)
			}
		})
	}
}

func TestMissingMemberWarnings(t *testing.T) {
	servers := []topology.ZKServer{
		{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
	}

	tests := []struct {
		name    string
		members map[int]member
		want    []serverWarning
	}{
		{
			name:    "declared server in membership",
			members: map[int]member{1: {MyID: 1}},
		},
		{
			name: "member removed",
			want: []serverWarning{
				{MyID: 1, Address: "10.0.0.1:2181", Messages: []string{
					"not in ensemble membership",
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := missingMemberWarnings(servers, tt.members)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("missingMemberWarnings() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestUnexpectedMemberWarnings(t *testing.T) {
	m := member{
		MyID:         1,
		Host:         "10.0.0.1",
		QuorumPort:   "2888",
		ElectionPort: "3888",
		ClientHost:   "10.0.0.1",
		ClientPort:   "2181",
	}

	tests := []struct {
		name    string
		servers []topology.ZKServer
		members map[int]member
		want    []serverWarning
	}{
		{
			name: "matching configuration",
			servers: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
			},
			members: map[int]member{1: m},
		},
		{
			name:    "member added",
			members: map[int]member{1: m},
			want: []serverWarning{
				{MyID: 1, Address: "10.0.0.1:2181", Messages: []string{
					"in ensemble membership but not in the stored topology",
				}},
			},
		},
		{
			name: "member removed is not unexpected",
			servers: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
			},
		},
		{
			name: "host changed",
			servers: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.2:2181:2888:3888"},
			},
			members: map[int]member{1: m},
			want: []serverWarning{
				{MyID: 1, Address: "10.0.0.1:2181", Messages: []string{
					"address differs (topology=10.0.0.2:2181:2888:3888, actual=10.0.0.1:2181:2888:3888)",
				}},
			},
		},
		{
			name: "election port changed",
			servers: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3889"},
			},
			members: map[int]member{1: m},
			want: []serverWarning{
				{MyID: 1, Address: "10.0.0.1:2181", Messages: []string{
					"address differs (topology=10.0.0.1:2181:2888:3889, actual=10.0.0.1:2181:2888:3888)",
				}},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := unexpectedMemberWarnings(tt.servers, tt.members)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("unexpectedMemberWarnings() = %+v, want %+v", got, tt.want)
			}
		})
	}
}
