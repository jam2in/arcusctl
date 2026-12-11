package zk

import (
	"reflect"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestCheckScaleOut(t *testing.T) {
	const version = 0x100000000
	server1 := topology.ZKServer{MyID: 1, Address: "10.0.0.1:2181:2888:3888"}
	server2 := topology.ZKServer{MyID: 2, Address: "10.0.0.2:2181:2888:3888"}
	server3 := topology.ZKServer{MyID: 3, Address: "10.0.0.3:2181:2888:3888"}
	server4 := topology.ZKServer{MyID: 4, Address: "10.0.0.4:2181:2888:3888"}
	changed := topology.ZKServer{MyID: 3, Address: "10.0.0.3:22181:2888:3888"}

	membersOf := func(servers []topology.ZKServer) membershipSnapshot {
		members := make(map[int]member, len(servers))
		for _, server := range servers {
			host, clientPort, quorumPort, electionPort := server.ParseAddress()
			members[server.MyID] = member{
				MyID:         server.MyID,
				Host:         host,
				ClientHost:   host,
				ClientPort:   clientPort,
				QuorumPort:   quorumPort,
				ElectionPort: electionPort,
			}
		}
		return membershipSnapshot{Members: members, Version: version}
	}

	tests := []struct {
		name    string
		stored  []topology.ZKServer
		live    []topology.ZKServer
		joining []topology.ZKServer
		want    scaleOutPlan
		wantErr string
	}{
		{
			name:    "new and already added servers in one input",
			stored:  []topology.ZKServer{server1, server2},
			live:    []topology.ZKServer{server1, server2},
			joining: []topology.ZKServer{server4, server3, server2},
			want: scaleOutPlan{
				Targets:       []topology.ZKServer{server3, server4},
				AlreadyAdded:  []int{2},
				ConfigVersion: version,
			},
		},
		{
			name:    "completed rerun has no targets",
			stored:  []topology.ZKServer{server1, server2},
			live:    []topology.ZKServer{server1, server2},
			joining: []topology.ZKServer{server2, server1},
			want:    scaleOutPlan{AlreadyAdded: []int{1, 2}, ConfigVersion: version},
		},
		{
			name:    "live member is not in stored topology",
			stored:  []topology.ZKServer{server1},
			live:    []topology.ZKServer{server1, server2},
			joining: []topology.ZKServer{server3},
			wantErr: "not in the stored topology",
		},
		{
			name:    "live member matches input but is not in stored topology",
			stored:  []topology.ZKServer{server1},
			live:    []topology.ZKServer{server1, server3},
			joining: []topology.ZKServer{server3},
			wantErr: "not in the stored topology",
		},
		{
			name:    "stored server is missing from live membership",
			stored:  []topology.ZKServer{server1, server2},
			live:    []topology.ZKServer{server1},
			joining: []topology.ZKServer{server3},
			wantErr: "not in the ensemble membership",
		},
		{
			name:    "live member address does not match stored topology",
			stored:  []topology.ZKServer{server1, server3},
			live:    []topology.ZKServer{server1, changed},
			joining: []topology.ZKServer{server4},
			wantErr: "myid=3 has a different address",
		},
		{
			name:    "input conflicts with stored topology",
			stored:  []topology.ZKServer{server1, server3},
			live:    []topology.ZKServer{server1, server3},
			joining: []topology.ZKServer{changed},
			wantErr: "myid=3 has different settings",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := checkScaleOut(test.stored, test.joining, membersOf(test.live))
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Errorf("checkScaleOut() error = %v, want containing %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("checkScaleOut() error = %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("checkScaleOut() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestCheckScaleOutConflicts(t *testing.T) {
	servers := []topology.ZKServer{
		{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
		{
			MyID:    2,
			Address: "10.0.0.2:2181:2888:3888",
			Config: &topology.ZKConfig{
				DataDir: "/data/zk",
				Properties: map[string]string{
					"autopurge.snapRetainCount": "5",
					"autopurge.purgeInterval":   "1",
				},
			},
		},
	}

	tests := []struct {
		name    string
		joining []topology.ZKServer
		wantErr string
	}{
		{
			name: "new server",
			joining: []topology.ZKServer{
				{MyID: 3, Address: "10.0.0.3:2181:2888:3888"},
			},
		},
		{
			name: "same host with different ports",
			joining: []topology.ZKServer{
				{MyID: 3, Address: "10.0.0.1:2182:2889:3889"},
			},
		},
		{
			name: "same host and client port with different peer ports",
			joining: []topology.ZKServer{
				{MyID: 4, Address: "10.0.0.1:2181:3284:3384"},
			},
			wantErr: "myid=4 cannot use 10.0.0.1:2181: port already assigned to myid=1",
		},
		{
			name: "quorum port collides with existing election port",
			joining: []topology.ZKServer{
				{MyID: 4, Address: "10.0.0.1:3184:3888:3384"},
			},
			wantErr: "myid=4 cannot use 10.0.0.1:3888: port already assigned to myid=1",
		},
		{
			name: "two new servers share a port",
			joining: []topology.ZKServer{
				{MyID: 4, Address: "10.0.0.3:3184:3284:3384"},
				{MyID: 5, Address: "10.0.0.3:3185:3284:3385"},
			},
			wantErr: "myid=5 cannot use 10.0.0.3:3284: port already assigned to myid=4",
		},
		{
			name: "identical existing server without config",
			joining: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
			},
		},
		{
			name: "identical config with separately allocated map",
			joining: []topology.ZKServer{
				{
					MyID:    2,
					Address: "10.0.0.2:2181:2888:3888",
					Config: &topology.ZKConfig{
						DataDir: "/data/zk",
						Properties: map[string]string{
							"autopurge.purgeInterval":   "1",
							"autopurge.snapRetainCount": "5",
						},
					},
				},
			},
		},
		{
			name: "same myid with different address",
			joining: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.3:2181:2888:3888"},
			},
			wantErr: "myid=1 has different settings",
		},
		{
			name: "same address with different myid",
			joining: []topology.ZKServer{
				{MyID: 3, Address: "10.0.0.1:2181:2888:3888"},
			},
			wantErr: "address 10.0.0.1:2181:2888:3888 is already assigned to myid=1",
		},
		{
			name: "existing config omitted",
			joining: []topology.ZKServer{
				{MyID: 2, Address: "10.0.0.2:2181:2888:3888"},
			},
			wantErr: "myid=2 has different settings",
		},
		{
			name: "config added to existing server",
			joining: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888", Config: &topology.ZKConfig{DataDir: "/data/zk"}},
			},
			wantErr: "myid=1 has different settings",
		},
		{
			name: "changed config directory",
			joining: []topology.ZKServer{
				{
					MyID:    2,
					Address: "10.0.0.2:2181:2888:3888",
					Config: &topology.ZKConfig{
						DataDir: "/data/other",
						Properties: map[string]string{
							"autopurge.snapRetainCount": "5",
							"autopurge.purgeInterval":   "1",
						},
					},
				},
			},
			wantErr: "myid=2 has different settings",
		},
		{
			name: "changed config property",
			joining: []topology.ZKServer{
				{
					MyID:    2,
					Address: "10.0.0.2:2181:2888:3888",
					Config: &topology.ZKConfig{
						DataDir: "/data/zk",
						Properties: map[string]string{
							"autopurge.snapRetainCount": "10",
							"autopurge.purgeInterval":   "1",
						},
					},
				},
			},
			wantErr: "myid=2 has different settings",
		},
		{
			name: "identical server followed by conflicting server",
			joining: []topology.ZKServer{
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
				{MyID: 3, Address: "10.0.0.2:2181:2888:3888"},
			},
			wantErr: "address 10.0.0.2:2181:2888:3888 is already assigned to myid=2",
		},
		{
			name: "new and identical servers together",
			joining: []topology.ZKServer{
				{MyID: 3, Address: "10.0.0.3:2181:2888:3888"},
				{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := checkScaleOutConflicts(servers, test.joining)
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("checkScaleOutConflicts() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("checkScaleOutConflicts() error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}
