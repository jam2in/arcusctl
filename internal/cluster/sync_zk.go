package cluster

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
	"github.com/jam2in/arcusctl/internal/zk"
)

type syncZKTarget struct {
	ServiceCode string
	Current     string
	New         string
}

type syncZKPlan struct {
	Targets       []syncZKTarget
	AlreadySynced []string
}

func (t syncZKTarget) addressChanges() (added, removed []string) {
	current := strings.Split(normalizeZooKeeperAddress(t.Current), ",")
	next := strings.Split(normalizeZooKeeperAddress(t.New), ",")

	for _, addr := range next {
		if !slices.Contains(current, addr) {
			added = append(added, addr)
		}
	}
	for _, addr := range current {
		if !slices.Contains(next, addr) {
			removed = append(removed, addr)
		}
	}
	return added, removed
}

func SyncZK(serviceCodeList string) error {
	serviceCodes, err := parseServiceCodes(serviceCodeList)
	if err != nil {
		return err
	}

	plan, err := planSyncZK(serviceCodes)
	if err != nil {
		return fmt.Errorf("plan sync-zk: %w\nNo topology files were changed", err)
	}
	if len(plan.Targets) == 0 {
		fmt.Printf(
			"Nothing to do. ZooKeeper addresses are already up to date for %s.\n",
			strings.Join(plan.AlreadySynced, ", "),
		)
		return nil
	}

	if err := printSyncZKPlan(os.Stdout, plan); err != nil {
		return fmt.Errorf("print sync-zk plan: %w", err)
	}
	fmt.Println()
	if !internal.Confirm("Proceed with sync-zk? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	for i, target := range plan.Targets {
		if err := recordZooKeeperAddresses(target); err != nil {
			return syncZKFailure(plan.Targets, i, err)
		}
		fmt.Printf("ZooKeeper addresses of Arcus cluster %q updated in topology.yaml.\n", target.ServiceCode)
	}
	return nil
}

func parseServiceCodes(serviceCodeList string) ([]string, error) {
	codes := strings.Split(serviceCodeList, ",")
	seen := make(map[string]bool, len(codes))
	for i, code := range codes {
		code = strings.TrimSpace(code)
		if code == "" {
			return nil, fmt.Errorf("empty service code at position %d", i+1)
		}
		if seen[code] {
			return nil, fmt.Errorf("service code %q is specified more than once", code)
		}
		seen[code] = true
		codes[i] = code
	}
	return codes, nil
}

func planSyncZK(serviceCodes []string) (syncZKPlan, error) {
	conns := newZKConnections()
	defer conns.closeAll()

	var plan syncZKPlan
	for _, serviceCode := range serviceCodes {
		_, topo, edition, err := loadCluster(serviceCode)
		if err != nil {
			return syncZKPlan{}, fmt.Errorf("load Arcus cluster %q: %w", serviceCode, err)
		}

		addresses, err := readZooKeeperAddresses(conns, topo, edition)
		if err != nil {
			return syncZKPlan{}, err
		}
		if normalizeZooKeeperAddress(topo.ZooKeeper) == normalizeZooKeeperAddress(addresses) {
			plan.AlreadySynced = append(plan.AlreadySynced, serviceCode)
			continue
		}
		plan.Targets = append(plan.Targets, syncZKTarget{
			ServiceCode: serviceCode,
			Current:     topo.ZooKeeper,
			New:         addresses,
		})
	}
	return plan, nil
}

func readZooKeeperAddresses(
	conns *zkConnections,
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
) (string, error) {
	conn, err := conns.get(topo.ZooKeeper)
	if err != nil {
		return "", fmt.Errorf("cluster %q: %w", topo.ServiceCode, err)
	}

	exists, err := clusterExistsInZKWith(conn, topo.ServiceCode, edition)
	if err != nil {
		return "", fmt.Errorf("%w\nCheck the zookeeper field (%s) in topology.yaml", err, topo.ZooKeeper)
	}
	if !exists {
		return "", fmt.Errorf(
			"service code %q is not registered in ZooKeeper %s",
			topo.ServiceCode, topo.ZooKeeper,
		)
	}

	addresses, err := zk.ReadClientAddresses(conn)
	if err != nil {
		return "", fmt.Errorf(
			"read client addresses for %q from ZooKeeper %s: %w",
			topo.ServiceCode, topo.ZooKeeper, err,
		)
	}
	return addresses, nil
}

func printSyncZKPlan(out io.Writer, plan syncZKPlan) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SERVICECODE\tACTION\tADDED\tREMOVED")

	for _, target := range plan.Targets {
		added, removed := target.addressChanges()
		fmt.Fprintf(w, "%s\tupdate\t%s\t%s\n",
			target.ServiceCode,
			orDash(strings.Join(added, ", ")),
			orDash(strings.Join(removed, ", ")),
		)
	}
	for _, serviceCode := range plan.AlreadySynced {
		fmt.Fprintf(w, "%s\tskip\t-\t-\n", serviceCode)
	}
	return w.Flush()
}

func recordZooKeeperAddresses(target syncZKTarget) error {
	stored, err := store.LoadClusterTopology(target.ServiceCode)
	if err != nil {
		return fmt.Errorf("load stored topology of %q: %w", target.ServiceCode, err)
	}

	if normalizeZooKeeperAddress(stored.ZooKeeper) != normalizeZooKeeperAddress(target.Current) {
		return fmt.Errorf("ZooKeeper addresses of Arcus cluster %q changed after planning", target.ServiceCode)
	}

	stored.ZooKeeper = target.New
	if err := store.SaveClusterTopology(target.ServiceCode, stored); err != nil {
		return fmt.Errorf("save stored topology of %q: %w", target.ServiceCode, err)
	}
	return nil
}

func syncZKFailure(targets []syncZKTarget, failed int, cause error) error {
	names := make([]string, len(targets))
	for i, target := range targets {
		names[i] = target.ServiceCode
	}
	return fmt.Errorf(
		"sync-zk stopped: %w\n"+
			"  Completed:   %s\n"+
			"  Failed:      %s\n"+
			"  Not started: %s\n"+
			"Completed changes are not rolled back. Fix the cause and rerun the same command",
		cause,
		orDash(strings.Join(names[:failed], ", ")),
		names[failed],
		orDash(strings.Join(names[failed+1:], ", ")),
	)
}
