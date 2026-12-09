package cluster

import (
	"strings"
	"testing"
)

func TestParseReplicationStats(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		want    replicationStats
		wantErr bool
	}{
		{
			name:   "synced master",
			output: "STAT mode master\r\nSTAT state RUN\r\nSTAT master_host 192.0.2.21\r\nEND\r\n",
			want:   replicationStats{Mode: "master", State: "RUN"},
		},
		{
			name:   "slave that is still catching up",
			output: "STAT mode slave\nSTAT state ASYNC_RUN\nEND\n",
			want:   replicationStats{Mode: "slave", State: "ASYNC_RUN"},
		},
		{
			name:   "fields after END are ignored",
			output: "STAT mode alone\nSTAT state INIT\nEND\nSTAT mode master\n",
			want:   replicationStats{Mode: "alone", State: "INIT"},
		},
		{
			name:    "missing END",
			output:  "STAT mode master\r\nSTAT state RUN\r\n",
			wantErr: true,
		},
		{
			name:   "master with no slave connected reports no state",
			output: "STAT mode master\r\nEND\r\n",
			want:   replicationStats{Mode: "master"},
		},
		{
			name:    "missing mode",
			output:  "STAT state RUN\r\nEND\r\n",
			wantErr: true,
		},
		{
			name:    "error reply from a node without replication",
			output:  "ERROR\r\n",
			wantErr: true,
		},
		{
			name:    "empty output",
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseReplicationStats(test.output)
			if test.wantErr {
				if err == nil {
					t.Fatalf("parseReplicationStats() = %+v, want error", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Errorf("parseReplicationStats() = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestReplicationStatsIsSynced(t *testing.T) {
	tests := []struct {
		stats replicationStats
		mode  string
		want  bool
	}{
		{replicationStats{Mode: "master", State: "RUN"}, "master", true},
		{replicationStats{Mode: "slave", State: "RUN"}, "slave", true},
		{replicationStats{Mode: "slave", State: "RUN"}, "master", false},
		{replicationStats{Mode: "slave", State: "BUILD"}, "slave", false},
		{replicationStats{Mode: "master", State: "ASYNC_RUN"}, "master", false},
		{replicationStats{Mode: "alone", State: "RUN"}, "master", false},
		{replicationStats{Mode: "master"}, "master", false},
	}

	for _, test := range tests {
		if got := test.stats.isSynced(test.mode); got != test.want {
			t.Errorf("%+v.isSynced(%q) = %t, want %t", test.stats, test.mode, got, test.want)
		}
	}
}

func TestReplicationStatsUnsyncedReason(t *testing.T) {
	tests := []struct {
		name  string
		stats replicationStats
		mode  string
		want  string
	}{
		{"synced", replicationStats{Mode: "slave", State: "RUN"}, "slave", ""},
		{
			"master with no slave connected",
			replicationStats{Mode: "master"}, "master",
			"a:1 reports mode master with no slave connected",
		},
		{
			"slave still catching up",
			replicationStats{Mode: "slave", State: "BUILD"}, "slave",
			"a:1 reports mode slave, state BUILD; want mode slave, state RUN",
		},
		{
			"master replicating asynchronously",
			replicationStats{Mode: "master", State: "ASYNC_RUN"}, "master",
			"a:1 reports mode master, state ASYNC_RUN; want mode master, state RUN",
		},
		{
			"roles not changed yet",
			replicationStats{Mode: "slave", State: "RUN"}, "master",
			"a:1 reports mode slave, state RUN; want mode master, state RUN",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.stats.unsyncedReason("a:1", test.mode); got != test.want {
				t.Errorf("unsyncedReason() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestGroupRolesOf(t *testing.T) {
	synced := func(mode string) replicationStats {
		return replicationStats{Mode: mode, State: replicationSyncedState}
	}

	tests := []struct {
		name           string
		topologyMaster replicationStats
		topologySlave  replicationStats
		want           groupRoles
	}{
		{"as topology", synced("master"), synced("slave"), rolesAsTopology},
		{"reversed", synced("slave"), synced("master"), rolesReversed},
		{"no slave connected", replicationStats{Mode: "master"}, replicationStats{Mode: "slave"}, rolesUnsynced},
		{"slave catching up", replicationStats{Mode: "master", State: "ASYNC_RUN"}, replicationStats{Mode: "slave", State: "BUILD"}, rolesUnsynced},
		{"master replicating asynchronously", replicationStats{Mode: "master", State: "ASYNC_RUN"}, synced("slave"), rolesUnsynced},
		{"reversed, master replicating asynchronously", synced("slave"), replicationStats{Mode: "master", State: "ASYNC_RUN"}, rolesUnsynced},
		{"both report master", synced("master"), synced("master"), rolesUnsynced},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := groupRolesOf(test.topologyMaster, test.topologySlave); got != test.want {
				t.Errorf("groupRolesOf() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestCheckSwitchoverReply(t *testing.T) {
	tests := []struct {
		name    string
		output  string
		wantErr string
	}{
		{name: "ok", output: "OK\r\n"},
		{name: "failure reply", output: "CLIENT_ERROR check the memcached log\r\n", wantErr: "CLIENT_ERROR check the memcached log"},
		{name: "empty reply", wantErr: "unexpected reply"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := checkSwitchoverReply(test.output)
			if test.wantErr == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}
