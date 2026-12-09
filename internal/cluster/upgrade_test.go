package cluster

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func grouped(address, group, role string) topology.CacheServer {
	return topology.CacheServer{
		Address: address,
		Group:   &topology.GroupInfo{Name: group, Role: role},
	}
}

func addresses(servers []topology.CacheServer) []string {
	var result []string
	for _, server := range servers {
		result = append(result, server.Address)
	}
	return result
}

func TestSelectUpgradeTargets(t *testing.T) {
	community := &topology.ClusterTopology{Servers: []topology.CacheServer{
		{Address: "a:1"}, {Address: "b:1"}, {Address: "c:1"},
	}}
	enterprise := &topology.ClusterTopology{Servers: []topology.CacheServer{
		grouped("a:1", "g1", "slave"),
		grouped("b:1", "g1", "master"),
		grouped("c:1", "g2", "master"),
		grouped("d:1", "g2", "slave"),
	}}

	tests := []struct {
		name    string
		topo    *topology.ClusterTopology
		edition topology.ClusterEdition
		nodes   []string
		groups  []string
		all     bool
		want    []string
		wantErr string
	}{
		{
			name:    "community nodes keep the order given",
			topo:    community,
			edition: topology.CommunityEdition,
			nodes:   []string{"c:1", "a:1"},
			want:    []string{"c:1", "a:1"},
		},
		{
			name:    "community all uses topology order",
			topo:    community,
			edition: topology.CommunityEdition,
			all:     true,
			want:    []string{"a:1", "b:1", "c:1"},
		},
		{
			name:    "community rejects group",
			topo:    community,
			edition: topology.CommunityEdition,
			groups:  []string{"g1"},
			wantErr: "--group is not allowed",
		},
		{
			name:    "community rejects unknown node",
			topo:    community,
			edition: topology.CommunityEdition,
			nodes:   []string{"z:1"},
			wantErr: `"z:1" not found`,
		},
		{
			name:    "community rejects duplicated node",
			topo:    community,
			edition: topology.CommunityEdition,
			nodes:   []string{"a:1", "a:1"},
			wantErr: "more than once",
		},
		{
			name:    "enterprise groups keep the order given and list the master first",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			groups:  []string{"g2", "g1"},
			want:    []string{"c:1", "d:1", "b:1", "a:1"},
		},
		{
			name:    "enterprise all uses group order of the topology",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			all:     true,
			want:    []string{"b:1", "a:1", "c:1", "d:1"},
		},
		{
			name:    "enterprise rejects node",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			nodes:   []string{"a:1"},
			wantErr: "--node is not allowed",
		},
		{
			name:    "enterprise rejects unknown group",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			groups:  []string{"g9"},
			wantErr: `group "g9" not found`,
		},
		{
			name:    "enterprise rejects duplicated group",
			topo:    enterprise,
			edition: topology.EnterpriseEdition,
			groups:  []string{"g1", "g1"},
			wantErr: "more than once",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := selectUpgradeTargets(test.topo, test.edition, test.nodes, test.groups, test.all)
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, test.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(addresses(got), test.want) {
				t.Errorf("targets = %v, want %v", addresses(got), test.want)
			}
		})
	}
}

func TestVersionPattern(t *testing.T) {
	tests := []struct {
		version string
		valid   bool
	}{
		{"1.16.2", true},
		{"0.12.2-E", true},
		{"1.17.0-rc1+build.5", false},
		{"1.16.2_1", false},
		{"0.12.2-e", false},
		{"1.16.", false},
		{"1..16", false},
		{"", false},
		{"1.16 2", false},
		{"1.16.2;reboot", false},
		{"../1.16.2", false},
		{"-1.16.2", false},
	}

	for _, test := range tests {
		if got := versionPattern.MatchString(test.version); got != test.valid {
			t.Errorf("versionPattern.MatchString(%q) = %t, want %t", test.version, got, test.valid)
		}
	}
}

func TestPlanUpgrade(t *testing.T) {
	servers := []topology.CacheServer{{Address: "a:1"}, {Address: "b:1"}, {Address: "c:1"}}

	tests := []struct {
		name    string
		probes  []cacheProbe
		want    []upgradeStep
		wantErr []string
	}{
		{
			name: "nodes at the target are skipped, older upgraded, newer downgraded",
			probes: []cacheProbe{
				{Server: servers[0], Version: "1.16.2"},
				{Server: servers[1], Version: "1.16.1"},
				{Server: servers[2], Version: "1.16.10"},
			},
			want: []upgradeStep{
				{Server: servers[0], Current: "1.16.2", Action: actionSkip},
				{Server: servers[1], Current: "1.16.1", Action: actionUpgrade},
				{Server: servers[2], Current: "1.16.10", Action: actionDowngrade},
			},
		},
		{
			name: "every node at the target needs no upgrade",
			probes: []cacheProbe{
				{Server: servers[0], Version: "1.16.2"},
				{Server: servers[1], Version: "1.16.2"},
				{Server: servers[2], Version: "1.16.2"},
			},
			want: []upgradeStep{
				{Server: servers[0], Current: "1.16.2", Action: actionSkip},
				{Server: servers[1], Current: "1.16.2", Action: actionSkip},
				{Server: servers[2], Current: "1.16.2", Action: actionSkip},
			},
		},
		{
			name: "results keep their server association and order",
			probes: []cacheProbe{
				{Server: servers[2], Version: "1.16.1"},
				{Server: servers[0], Version: "1.16.2"},
			},
			want: []upgradeStep{
				{Server: servers[2], Current: "1.16.1", Action: actionUpgrade},
				{Server: servers[0], Current: "1.16.2", Action: actionSkip},
			},
		},
		{
			name: "a node that does not respond aborts the plan",
			probes: []cacheProbe{
				{Server: servers[0], Version: "1.16.1"},
				{Server: servers[1], Err: errors.New("cannot connect to the cache port")},
				{Server: servers[2], Version: "1.16.1"},
			},
			wantErr: []string{"b:1", "cannot connect to the cache port", "arcusctl cluster status my-cluster"},
		},
		{
			name: "every unresponsive node is named",
			probes: []cacheProbe{
				{Server: servers[0], Err: io.EOF},
				{Server: servers[1], Version: "1.16.1"},
				{Server: servers[2], Err: errors.New("SSH connection failed")},
			},
			wantErr: []string{"a:1", "EOF", "c:1", "SSH connection failed"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := planUpgrade("my-cluster", test.probes, "1.16.2")
			if len(test.wantErr) > 0 {
				if err == nil {
					t.Fatal("error = nil, want error")
				}
				if got != nil {
					t.Errorf("steps = %+v, want nil when a probe fails", got)
				}
				for _, want := range test.wantErr {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error = %q, want containing %q", err, want)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.EqualFunc(got, test.want, func(a, b upgradeStep) bool {
				return a.Server.Address == b.Server.Address && a.Current == b.Current && a.Action == b.Action
			}) {
				t.Errorf("steps = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestPrintUpgradePlan(t *testing.T) {
	tests := []struct {
		name     string
		edition  topology.ClusterEdition
		steps    []upgradeStep
		reversed []string
		want     string
	}{
		{
			name:    "community table",
			edition: topology.CommunityEdition,
			steps: []upgradeStep{
				{Server: topology.CacheServer{Address: "192.0.2.21:11211"}, Current: "1.16.2", Action: actionSkip},
				{Server: topology.CacheServer{Address: "192.0.2.22:11211"}, Current: "1.16.1", Action: actionUpgrade},
				{Server: topology.CacheServer{Address: "192.0.2.23:11211"}, Current: "1.17.0", Action: actionDowngrade},
			},
			want: `Arcus cluster "my-cluster" will be changed to 1.16.2.

ADDRESS           CURRENT  TARGET  ACTION
192.0.2.21:11211  1.16.2   1.16.2  skip
192.0.2.22:11211  1.16.1   1.16.2  upgrade
192.0.2.23:11211  1.17.0   1.16.2  downgrade

Attention:
  - Cache nodes are changed one after another with no wait between them. Wait and check the cluster yourself before changing more.
`,
		},
		{
			name:    "enterprise table with a master-only group to upgrade",
			edition: topology.EnterpriseEdition,
			steps: []upgradeStep{
				{Server: grouped("192.0.2.22:11211", "g1", "master"), Current: "0.12.2-E", Action: actionSkip},
				{Server: grouped("192.0.2.21:11211", "g1", "slave"), Current: "0.12.2-E", Action: actionSkip},
				{Server: grouped("192.0.2.23:11211", "g2", "master"), Current: "0.12.1-E", Action: actionUpgrade},
				{Server: grouped("192.0.2.24:11211", "g3", "master"), Current: "0.12.2-E", Action: actionSkip},
			},
			want: `Arcus cluster "my-cluster" will be changed to 0.12.2-E.

GROUP  ROLE    ADDRESS           CURRENT   TARGET    ACTION
g1     master  192.0.2.22:11211  0.12.2-E  0.12.2-E  skip
g1     slave   192.0.2.21:11211  0.12.2-E  0.12.2-E  skip
g2     master  192.0.2.23:11211  0.12.1-E  0.12.2-E  upgrade
g3     master  192.0.2.24:11211  0.12.2-E  0.12.2-E  skip

Attention:
  - Replication groups are changed one after another with no wait between them. Wait and check the cluster yourself before changing more.
  - Group "g2" has no slave. Its data will be lost when the master is restarted.
`,
		},
		{
			name:    "enterprise groups whose roles are reversed",
			edition: topology.EnterpriseEdition,
			steps: []upgradeStep{
				{Server: grouped("192.0.2.22:11211", "g1", "master"), Current: "0.12.2-E", Action: actionSkip},
				{Server: grouped("192.0.2.21:11211", "g1", "slave"), Current: "0.12.2-E", Action: actionSkip},
				{Server: grouped("192.0.2.23:11211", "g2", "master"), Current: "0.12.2-E", Action: actionSkip},
				{Server: grouped("192.0.2.24:11211", "g2", "slave"), Current: "0.12.2-E", Action: actionSkip},
			},
			reversed: []string{"g1", "g2"},
			want: `Arcus cluster "my-cluster" will be changed to 0.12.2-E.

GROUP  ROLE    ADDRESS           CURRENT   TARGET    ACTION
g1     master  192.0.2.22:11211  0.12.2-E  0.12.2-E  skip
g1     slave   192.0.2.21:11211  0.12.2-E  0.12.2-E  skip
g2     master  192.0.2.23:11211  0.12.2-E  0.12.2-E  skip
g2     slave   192.0.2.24:11211  0.12.2-E  0.12.2-E  skip

Attention:
  - Replication groups are changed one after another with no wait between them. Wait and check the cluster yourself before changing more.
  - group g1: roles are reversed from the topology; they will be switched back.
  - group g2: roles are reversed from the topology; they will be switched back.
`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			version := "1.16.2"
			if test.edition == topology.EnterpriseEdition {
				version = "0.12.2-E"
			}

			var out bytes.Buffer
			printUpgradePlan(&out, "my-cluster", test.edition, version, test.steps, test.reversed)
			if out.String() != test.want {
				t.Errorf("plan =\n%s\nwant\n%s", out.String(), test.want)
			}
		})
	}
}

func TestGroupSteps(t *testing.T) {
	steps := []upgradeStep{
		{Server: grouped("a:1", "g1", "master"), Action: actionSkip},
		{Server: grouped("c:1", "g2", "master"), Action: actionSkip},
		{Server: grouped("b:1", "g1", "slave"), Action: actionSkip},
	}

	var got [][]string
	groups := groupSteps(steps)
	for _, group := range groups {
		var members []string
		for _, step := range group {
			members = append(members, step.Server.Address)
		}
		got = append(got, members)
	}
	want := [][]string{{"a:1", "b:1"}, {"c:1"}}
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Fatalf("groupSteps() = %v, want %v", got, want)
	}

	master, slave := splitGroup(groups[0])
	if master.Server.Address != "a:1" || slave == nil || slave.Server.Address != "b:1" {
		t.Errorf("splitGroup() = %s, %v", master.Server.Address, slave)
	}

	master, slave = splitGroup(groups[1])
	if master.Server.Address != "c:1" || slave != nil {
		t.Errorf("splitGroup() of master-only group = %s, %v", master.Server.Address, slave)
	}
}

func TestMasterOnlyGroupsChangingVersion(t *testing.T) {
	steps := []upgradeStep{
		{Server: grouped("a:1", "g1", "master"), Action: actionUpgrade},
		{Server: grouped("c:1", "g2", "master"), Action: actionUpgrade},
		{Server: grouped("d:1", "g3", "master"), Action: actionSkip},
		{Server: grouped("b:1", "g1", "slave"), Action: actionUpgrade},
		{Server: grouped("e:1", "g4", "master"), Action: actionDowngrade},
	}

	got := masterOnlyGroupsChangingVersion(steps)
	want := []string{"g2", "g4"}
	if !slices.Equal(got, want) {
		t.Errorf("masterOnlyGroupsChangingVersion() = %v, want %v", got, want)
	}
}

func TestGroupsToProcess(t *testing.T) {
	steps := []upgradeStep{
		{Server: grouped("a:1", "g1", "master"), Action: actionSkip},
		{Server: grouped("b:1", "g1", "slave"), Action: actionSkip},
		{Server: grouped("c:1", "g2", "master"), Action: actionUpgrade},
		{Server: grouped("d:1", "g2", "slave"), Action: actionSkip},
		{Server: grouped("e:1", "g3", "master"), Action: actionSkip},
		{Server: grouped("f:1", "g3", "slave"), Action: actionSkip},
	}

	tests := []struct {
		name     string
		reversed []string
		want     []string
	}{
		{"only groups with a node to upgrade", nil, []string{"g2"}},
		{"reversed group with nothing to upgrade", []string{"g1"}, []string{"g1", "g2"}},
		{"reversed group that also needs an upgrade", []string{"g2"}, []string{"g2"}},
		{"topology order is kept", []string{"g3", "g1"}, []string{"g1", "g2", "g3"}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var got []string
			for _, group := range groupsToProcess(steps, test.reversed) {
				got = append(got, group[0].Server.Group.Name)
			}
			if !slices.Equal(got, test.want) {
				t.Errorf("groupsToProcess() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestVersionEdition(t *testing.T) {
	tests := []struct {
		version string
		want    topology.ClusterEdition
	}{
		{"1.16.1", topology.CommunityEdition},
		{"0.12.1-E", topology.EnterpriseEdition},
		{"0.12.1-e", topology.CommunityEdition},
		{"1.16.1-E2", topology.CommunityEdition},
	}

	for _, test := range tests {
		t.Run(test.version, func(t *testing.T) {
			if got := versionEdition(test.version); got != test.want {
				t.Errorf("versionEdition(%q) = %s, want %s", test.version, got, test.want)
			}
		})
	}
}

func TestCompareVersions(t *testing.T) {
	tests := []struct {
		a, b string
		want int
	}{
		{"1.16.1", "1.16.1", 0},
		{"1.16.1", "1.16.2", -1},
		{"1.9.0", "1.10.0", -1},
		{"1.16.10", "1.16.2", 1},
		{"0.12.1-E", "0.11.0-E", 1},
		{"1.16", "1.16.0", -1},
	}

	for _, test := range tests {
		t.Run(test.a+" vs "+test.b, func(t *testing.T) {
			if got := compareVersions(test.a, test.b); got != test.want {
				t.Errorf("compareVersions(%q, %q) = %d, want %d", test.a, test.b, got, test.want)
			}
		})
	}
}
