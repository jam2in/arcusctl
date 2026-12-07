package zk

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func TestSummarizeEnsemble(t *testing.T) {
	meta := &store.ZKMeta{
		Name:       "test-zk",
		DeployedAt: time.Date(2026, 11, 30, 18, 10, 2, 0, time.UTC),
	}

	servers := []topology.ZKServer{
		{MyID: 1, Address: "10.0.0.1:2181:2888:3888"},
		{MyID: 2, Address: "10.0.0.2:2181:2888:3888"},
		{MyID: 3, Address: "10.0.0.3:2181:2888:3888"},
	}

	newMember := func(myID int, quorumPort string) member {
		host := fmt.Sprintf("10.0.0.%d", myID)
		return member{
			MyID:         myID,
			Host:         host,
			QuorumPort:   quorumPort,
			ElectionPort: "3888",
			ClientHost:   host,
			ClientPort:   "2181",
		}
	}

	refused := fmt.Errorf("dial tcp: %w", errors.New("connection refused"))

	// probesFor probes every declared server; myids in down did not respond.
	probesFor := func(down ...int) []serverProbe {
		var probes []serverProbe
		for _, server := range servers {
			probe := serverProbe{
				MyID:    server.MyID,
				Address: fmt.Sprintf("10.0.0.%d:2181", server.MyID),
			}
			if slices.Contains(down, server.MyID) {
				probe.Err = refused
			}
			probes = append(probes, probe)
		}
		return probes
	}

	summary := func(want string) ensembleSummary {
		return ensembleSummary{
			Name:       "test-zk",
			Servers:    want,
			DeployedAt: "2026-11-30 18:10:02",
		}
	}

	tests := []struct {
		name          string
		members       map[int]member
		membershipErr error
		probes        []serverProbe
		want          ensembleSummary
		wantMessages  []string
	}{
		{
			name: "all declared servers respond",
			members: map[int]member{
				1: newMember(1, "2888"),
				2: newMember(2, "2888"),
				3: newMember(3, "2888"),
			},
			probes: probesFor(),
			want:   summary("3/3"),
		},
		{
			name: "stopped server is counted out without a warning",
			members: map[int]member{
				1: newMember(1, "2888"),
				2: newMember(2, "2888"),
				3: newMember(3, "2888"),
			},
			probes: probesFor(2),
			want:   summary("2/3"),
		},
		{
			name: "declared server missing from membership is warned",
			members: map[int]member{
				1: newMember(1, "2888"),
				2: newMember(2, "2888"),
			},
			probes: probesFor(),
			want:   summary("2/3"),
			wantMessages: []string{
				"myid=3 (10.0.0.3:2181): not in ensemble membership",
			},
		},
		{
			name: "member with a different address is warned",
			members: map[int]member{
				1: newMember(1, "2888"),
				2: newMember(2, "2889"),
				3: newMember(3, "2888"),
			},
			probes: probesFor(),
			want:   summary("3/3"),
			wantMessages: []string{
				"myid=2 (10.0.0.2:2181): address differs " +
					"(topology=10.0.0.2:2181:2888:3888, actual=10.0.0.2:2181:2889:3888)",
			},
		},
		{
			name: "undeclared member is warned",
			members: map[int]member{
				1: newMember(1, "2888"),
				2: newMember(2, "2888"),
				3: newMember(3, "2888"),
				4: newMember(4, "2888"),
			},
			probes: probesFor(),
			want:   summary("3/3"),
			wantMessages: []string{
				"myid=4 (10.0.0.4:2181): in ensemble membership but not in the stored topology",
			},
		},
		{
			name: "messages are ordered by myid",
			members: map[int]member{
				2: newMember(2, "2888"),
				3: newMember(3, "2889"),
				5: newMember(5, "2888"),
				4: newMember(4, "2888"),
			},
			probes: probesFor(2),
			want:   summary("1/3"),
			wantMessages: []string{
				"myid=1 (10.0.0.1:2181): not in ensemble membership",
				"myid=3 (10.0.0.3:2181): address differs " +
					"(topology=10.0.0.3:2181:2888:3888, actual=10.0.0.3:2181:2889:3888)",
				"myid=4 (10.0.0.4:2181): in ensemble membership but not in the stored topology",
				"myid=5 (10.0.0.5:2181): in ensemble membership but not in the stored topology",
			},
		},
		{
			name:          "membership unavailable",
			membershipErr: errors.New("read /zookeeper/config from 10.0.0.1:2181"),
			probes:        probesFor(2),
			want:          summary("unknown/3"),
			wantMessages: []string{
				"read /zookeeper/config from 10.0.0.1:2181",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotMessages := summarizeEnsemble(
				meta, servers, tt.members, tt.membershipErr, tt.probes,
			)
			if got != tt.want {
				t.Errorf("summary = %+v, want %+v", got, tt.want)
			}
			if !slices.Equal(gotMessages, tt.wantMessages) {
				t.Errorf("messages = %q, want %q", gotMessages, tt.wantMessages)
			}
		})
	}
}
