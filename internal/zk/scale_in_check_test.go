package zk

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestValidateNodeIDs(t *testing.T) {
	tests := []struct {
		name    string
		myIDs   []int
		wantErr bool
	}{
		{name: "single", myIDs: []int{3}},
		{name: "several", myIDs: []int{3, 1, 5}},
		{name: "zero", myIDs: []int{0}, wantErr: true},
		{name: "negative", myIDs: []int{2, -1}, wantErr: true},
		{name: "duplicate", myIDs: []int{3, 1, 3}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateNodeIDs(tt.myIDs)
			if (err != nil) != tt.wantErr {
				t.Fatalf("validateNodeIDs(%v) error = %v, wantErr %v", tt.myIDs, err, tt.wantErr)
			}
		})
	}
}

func TestCheckScaleIn(t *testing.T) {
	servers := []topology.ZKServer{
		{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
		{MyID: 2, Address: "10.0.0.2:2181:2888:3888"},
		{MyID: 3, Address: "10.0.0.3:2181:2888:3888"},
		{MyID: 4, Address: "10.0.0.4:2181:2888:3888"},
		{MyID: 5, Address: "10.0.0.5:2181:2888:3888"},
	}

	membersOf := func(myIDs ...int) membershipSnapshot {
		members := map[int]member{}
		for _, myID := range myIDs {
			host := fmt.Sprintf("10.0.0.%d", myID)
			members[myID] = member{
				MyID:         myID,
				Host:         host,
				QuorumPort:   "2888",
				ElectionPort: "3888",
				ClientHost:   host,
				ClientPort:   "2181",
			}
		}
		return membershipSnapshot{Members: members, Version: 0x100000000}
	}

	refused := fmt.Errorf("dial tcp: %w", errors.New("connection refused"))

	// probesWith reports myid=1 as the leader and the others as followers;
	// myids in down did not respond.
	probesWith := func(down ...int) []serverProbe {
		var probes []serverProbe
		for _, server := range servers {
			probe := serverProbe{MyID: server.MyID, Mntr: mntrResult{Mode: "follower"}}
			if server.MyID == 1 {
				probe.Mntr.Mode = "leader"
			}
			if slices.Contains(down, server.MyID) {
				probe = serverProbe{MyID: server.MyID, Err: refused}
			}
			probes = append(probes, probe)
		}
		return probes
	}

	tests := []struct {
		name               string
		servers            []topology.ZKServer
		membership         membershipSnapshot
		probes             []serverProbe
		unreachable        map[string]bool
		myIDs              []int
		wantTargets        []int
		wantLeaving        []int
		wantAlreadyRemoved []int
		wantErr            string
	}{
		{
			name:        "remove one follower",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4, 5),
			probes:      probesWith(),
			myIDs:       []int{3},
			wantTargets: []int{3},
			wantLeaving: []int{3},
		},
		{
			name:        "remove two of five including the leader",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4, 5),
			probes:      probesWith(),
			myIDs:       []int{2, 1},
			wantTargets: []int{1, 2},
			wantLeaving: []int{1, 2},
		},
		{
			name:       "remove three of five breaks the quorum",
			servers:    servers,
			membership: membersOf(1, 2, 3, 4, 5),
			probes:     probesWith(),
			myIDs:      []int{1, 2, 3},
			wantErr:    "at least 3 must remain to keep the quorum",
		},
		{
			name:       "a staying server is down",
			servers:    servers,
			membership: membersOf(1, 2, 3, 4, 5),
			probes:     probesWith(4),
			myIDs:      []int{2},
			wantErr:    "myid=4 on 10.0.0.4 stays in the ensemble but is not serving",
		},
		{
			name:        "a leaving server is down",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4, 5),
			probes:      probesWith(2),
			myIDs:       []int{2},
			wantTargets: []int{2},
			wantLeaving: []int{2},
		},
		{
			name:        "the reconfig finished in an earlier run",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4),
			probes:      probesWith(),
			myIDs:       []int{5},
			wantTargets: []int{5},
		},
		{
			name:               "already removed from the topology and the membership",
			servers:            servers[:4],
			membership:         membersOf(1, 2, 3, 4),
			probes:             probesWith(),
			myIDs:              []int{5},
			wantAlreadyRemoved: []int{5},
		},
		{
			name:       "a server only in the topology is not a target",
			servers:    servers,
			membership: membersOf(1, 2, 3, 4),
			probes:     probesWith(),
			myIDs:      []int{2},
			wantErr:    "myid=5 on 10.0.0.5 is in the stored topology but not in the ensemble membership",
		},
		{
			name:       "a member is not in the topology",
			servers:    servers[:4],
			membership: membersOf(1, 2, 3, 4, 5),
			probes:     probesWith(),
			myIDs:      []int{2},
			wantErr:    "myid=5 (10.0.0.5:2181:2888:3888) is in the ensemble membership but not in the stored topology",
		},
		{
			name:        "an unreachable target still answers",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4, 5),
			probes:      probesWith(),
			unreachable: map[string]bool{"10.0.0.2": true},
			myIDs:       []int{2},
			wantErr:     "cannot be reached over SSH but still answers",
		},
		{
			name:        "an unreachable target is down",
			servers:     servers,
			membership:  membersOf(1, 2, 3, 4, 5),
			probes:      probesWith(2),
			unreachable: map[string]bool{"10.0.0.2": true},
			myIDs:       []int{2},
			wantTargets: []int{2},
			wantLeaving: []int{2},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan, err := checkScaleIn(tt.servers, tt.membership, tt.probes, tt.unreachable, tt.myIDs)

			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("checkScaleIn() error = %v, want it to contain %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("checkScaleIn() unexpected error: %v", err)
			}

			var targets []int
			for _, target := range plan.Targets {
				targets = append(targets, target.Server.MyID)
			}
			if !slices.Equal(targets, tt.wantTargets) {
				t.Errorf("targets = %v, want %v", targets, tt.wantTargets)
			}
			if !slices.Equal(plan.Leaving, tt.wantLeaving) {
				t.Errorf("leaving = %v, want %v", plan.Leaving, tt.wantLeaving)
			}
			if !slices.Equal(plan.AlreadyRemoved, tt.wantAlreadyRemoved) {
				t.Errorf("already removed = %v, want %v", plan.AlreadyRemoved, tt.wantAlreadyRemoved)
			}
		})
	}
}

func TestEmptiedHosts(t *testing.T) {
	servers := []topology.ZKServer{
		{MyID: 1, Address: "host-a:2181:2888:3888"},
		{MyID: 2, Address: "host-b:2181:2888:3888"},
		{MyID: 3, Address: "host-c:2181:2888:3888"},
		{MyID: 4, Address: "host-c:2182:2889:3889"},
		{MyID: 5, Address: "host-d:2181:2888:3888"},
	}

	targetsOf := func(myIDs ...int) []scaleInTarget {
		var targets []scaleInTarget
		for _, server := range servers {
			if slices.Contains(myIDs, server.MyID) {
				targets = append(targets, scaleInTarget{Server: server})
			}
		}
		return targets
	}

	tests := []struct {
		name    string
		targets []scaleInTarget
		want    []string
	}{
		{name: "another server stays on the host", targets: targetsOf(3), want: nil},
		{name: "every server on the host leaves", targets: targetsOf(3, 4), want: []string{"host-c"}},
		{name: "several hosts are emptied", targets: targetsOf(4, 1, 3), want: []string{"host-a", "host-c"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := emptiedHosts(servers, tt.targets)
			if !slices.Equal(got, tt.want) {
				t.Errorf("emptiedHosts() = %v, want %v", got, tt.want)
			}
		})
	}
}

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
		removed []topology.ZKServer
		want    []string
	}{
		{
			name:    "one cluster uses the server",
			removed: serversOf("10.0.0.1:2181:2888:3888"),
			want:    []string{"svc-a"},
		},
		{
			name:    "an address after a space matches",
			removed: serversOf("10.0.0.4:2181:2888:3888"),
			want:    []string{"svc-b"},
		},
		{
			name:    "several clusters use the servers",
			removed: serversOf("10.0.0.5:2181:2888:3888", "10.0.0.2:2181:2888:3888"),
			want:    []string{"svc-a", "svc-c"},
		},
		{
			name:    "a different client port does not match",
			removed: serversOf("10.0.0.1:2182:2888:3888"),
			want:    nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := serviceCodesUsing(zooKeeperByServiceCode, tt.removed)
			if !slices.Equal(got, tt.want) {
				t.Errorf("serviceCodesUsing() = %v, want %v", got, tt.want)
			}
		})
	}
}
