package cluster

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
)

func TestSyncZKAddressChanges(t *testing.T) {
	tests := []struct {
		name    string
		next    string
		added   []string
		removed []string
	}{
		{"reordered", "zk1:2181,zk2:2181", nil, nil},
		{"added", "zk1:2181,zk2:2181,zk3:2181", []string{"zk3:2181"}, nil},
		{"removed", "zk2:2181", nil, []string{"zk1:2181"}},
		{"changed port", "zk1:2181,zk2:2182", []string{"zk2:2182"}, []string{"zk2:2181"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			target := syncZKTarget{Current: "zk2:2181, zk1:2181", New: tt.next}
			added, removed := target.addressChanges()
			if !slices.Equal(added, tt.added) || !slices.Equal(removed, tt.removed) {
				t.Errorf("addressChanges() = %v, %v, want %v, %v", added, removed, tt.added, tt.removed)
			}
		})
	}
}

func TestParseServiceCodes(t *testing.T) {
	tests := []struct {
		input   string
		want    []string
		wantErr string
	}{
		{input: "svc-a", want: []string{"svc-a"}},
		{input: "svc-b,svc-a", want: []string{"svc-b", "svc-a"}},
		{input: " svc-b, svc-a ", want: []string{"svc-b", "svc-a"}},
		{input: "", wantErr: "empty service code at position 1"},
		{input: ",svc-a", wantErr: "empty service code at position 1"},
		{input: "svc-a,,svc-b", wantErr: "empty service code at position 2"},
		{input: "svc-a, ,svc-b", wantErr: "empty service code at position 2"},
		{input: "svc-a,", wantErr: "empty service code at position 2"},
		{input: "svc-a,svc-b, svc-a", wantErr: "service code \"svc-a\" is specified more than once"},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := parseServiceCodes(tt.input)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || !slices.Equal(got, tt.want) {
				t.Errorf("parseServiceCodes() = %v, %v, want %v, nil", got, err, tt.want)
			}
		})
	}
}

func TestPrintSyncZKPlan(t *testing.T) {
	plan := syncZKPlan{
		Targets: []syncZKTarget{
			{ServiceCode: "cluster-a", Current: "zk1:2181", New: "zk3:2181,zk2:2181,zk1:2181"},
			{ServiceCode: "cluster-c", Current: "zk4:2181,zk1:2181", New: "zk1:2181"},
		},
		AlreadySynced: []string{"cluster-b"},
	}
	var out strings.Builder
	if err := printSyncZKPlan(&out, plan); err != nil {
		t.Fatal(err)
	}
	want := `SERVICECODE  ACTION  ADDED               REMOVED
cluster-a    update  zk2:2181, zk3:2181  -
cluster-c    update  -                   zk4:2181
cluster-b    skip    -                   -
`
	if got := out.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestRecordZooKeeperAddresses(t *testing.T) {
	target := syncZKTarget{
		ServiceCode: "svc",
		Current:     "zk1:2181,zk2:2181",
		New:         "zk1:2181,zk2:2181,zk3:2181",
	}
	tests := []struct {
		name    string
		stored  string
		want    string
		wantErr bool
	}{
		{"updated", target.Current, target.New, false},
		{"order changed", "zk2:2181, zk1:2181", target.New, false},
		{"changed after planning", "zk4:2181", "zk4:2181", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			previous := internal.Config.Home
			internal.Config.Home = t.TempDir()
			t.Cleanup(func() { internal.Config.Home = previous })

			raw := fmt.Sprintf("servicecode: svc\nzookeeper: %s\nglobalConfig:\n  options: -m 128\n", tt.stored)
			if err := store.SaveCluster(target.ServiceCode, nil, []byte(raw)); err != nil {
				t.Fatal(err)
			}

			err := recordZooKeeperAddresses(target)
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "changed after planning") {
					t.Fatalf("expected a conflict, got %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}

			topo, err := store.LoadClusterTopology(target.ServiceCode)
			if err != nil {
				t.Fatal(err)
			}
			if topo.ZooKeeper != tt.want || topo.GlobalConfig.Options != "-m 128" {
				t.Errorf("unexpected stored topology: %+v", topo)
			}
		})
	}
}

func TestSyncZKFailure(t *testing.T) {
	targets := []syncZKTarget{{ServiceCode: "svc-c"}, {ServiceCode: "svc-a"}, {ServiceCode: "svc-b"}}
	cause := errors.New("save failed")
	tests := []struct {
		failed     int
		completed  string
		notStarted string
	}{
		{0, "-", "svc-a, svc-b"},
		{1, "svc-c", "svc-b"},
		{2, "svc-c, svc-a", "-"},
	}
	for _, tt := range tests {
		code := targets[tt.failed].ServiceCode
		t.Run(code, func(t *testing.T) {
			err := syncZKFailure(targets, tt.failed, cause)
			want := fmt.Sprintf("Completed:   %s\n  Failed:      %s\n  Not started: %s\n", tt.completed, code, tt.notStarted)
			if !errors.Is(err, cause) || !strings.Contains(err.Error(), want) {
				t.Errorf("unexpected failure report: %v", err)
			}
		})
	}
}
