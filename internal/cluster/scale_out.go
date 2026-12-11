package cluster

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

// scaleOutUnit is one unit of addition: a cache node in a community cluster,
// or every cache node of a new group in an enterprise cluster.
type scaleOutUnit struct {
	Name         string
	Servers      []topology.CacheServer
	AlreadyAdded bool
}

type scaleOut struct {
	topo      *topology.ClusterTopology
	edition   topology.ClusterEdition
	meta      *store.ClusterMeta
	version   string
	completed []string
	failed    string
}

func ScaleOut(serviceCode, filename string) error {
	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		return err
	}
	if topo.ServiceCode != serviceCode || meta.ServiceCode != serviceCode {
		return fmt.Errorf("saved service code does not match %q", serviceCode)
	}
	if err := topo.Validate(); err != nil {
		return fmt.Errorf("invalid saved topology: %w", err)
	}

	additions, err := topology.LoadClusterScaleOut(filename)
	if err != nil {
		return err
	}
	units, err := planScaleOut(topo, additions, edition)
	if err != nil {
		return err
	}
	version, err := scaleOutVersion(meta, topo, edition)
	if err != nil {
		return err
	}

	targets := scaleOutTargets(units)
	if len(targets) == 0 {
		printScaleOutPlan(os.Stdout, topo, edition, version, units)
		fmt.Println("All additions are already saved. Nothing to change.")
		return nil
	}
	if err := checkRunningVersions(topo.Servers, version); err != nil {
		return err
	}
	if err := checkScaleOutRegistration(topo, targets, edition); err != nil {
		return err
	}

	printScaleOutPlan(os.Stdout, topo, edition, version, units)
	if !internal.Confirm("Proceed with scale-out? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	s := &scaleOut{
		topo:    topo,
		edition: edition,
		meta:    meta,
		version: version,
	}
	if err := installScaleOutServers(targets, topo.Path, version, edition); err != nil {
		err = fmt.Errorf("install binaries (no cluster membership changed): %w", err)
		s.printStopped(os.Stdout, units, err)
		return err
	}
	if err := s.addAll(units); err != nil {
		s.printStopped(os.Stdout, units, err)
		return err
	}

	fmt.Printf("Arcus cluster %q scaled out.\n", serviceCode)
	return nil
}

// checkRunningVersions refuses to add nodes while an existing node is down or
// runs a binary other than the recorded version, e.g. after an interrupted upgrade.
func checkRunningVersions(servers []topology.CacheServer, version string) error {
	for _, probe := range probeCacheServers(servers) {
		if probe.Err != nil {
			return fmt.Errorf("check existing cache node %s: %w; start it or check cluster status before scale-out", probe.Server.Address, probe.Err)
		}
		if probe.Version != version {
			return fmt.Errorf("cache node %s runs %s but metadata records %s; align versions with cluster upgrade before scale-out", probe.Server.Address, probe.Version, version)
		}
	}
	return nil
}

func checkScaleOutRegistration(topo *topology.ClusterTopology, servers []topology.CacheServer, edition topology.ClusterEdition) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()
	list, err := readCacheListWith(conn, topo, edition)
	if err != nil {
		return err
	}
	if list.Unregistered {
		return fmt.Errorf("cluster %q is not registered in ZooKeeper; restore its registration before scale-out", topo.ServiceCode)
	}
	if edition == topology.EnterpriseEdition {
		for _, node := range list.Nodes {
			for _, server := range servers {
				if node.Group != server.Group.Name {
					continue
				}
				found := false
				for _, expected := range servers {
					found = found || expected.Address == node.Address
				}
				if !found {
					return fmt.Errorf("replication group %q already has cache node %s in ZooKeeper; only new groups can be added", node.Group, node.Address)
				}
			}
		}
	}
	for _, server := range servers {
		// Mapping an address already used by another service or edition can
		// attach that process to the wrong cluster when it restarts.
		for _, candidate := range []topology.ClusterEdition{topology.CommunityEdition, topology.EnterpriseEdition} {
			zpath := path.Join(rootForEdition(candidate), internal.ZPATH_CACHE_SERVER_MAPPING, server.Address)
			children, _, err := conn.Children(zpath)
			if errors.Is(err, zk.ErrNoNode) {
				continue
			}
			if err != nil {
				return fmt.Errorf("check mappings of %s: %w", server.Address, err)
			}
			for _, child := range children {
				if candidate != edition || child != mappingNodeName(topo, server, edition) {
					return fmt.Errorf("cache node %s already has conflicting ZooKeeper mapping %s/%s; check its owner before scale-out", server.Address, zpath, child)
				}
			}
		}
		if node, ok := list.Nodes[server.Address]; ok && edition == topology.EnterpriseEdition &&
			(node.Group != server.Group.Name || node.Role != server.Group.Role) {
			return fmt.Errorf("cache node %s already joined as group %s, role %s; check its state before retrying", server.Address, node.Group, node.Role)
		}
	}
	return nil
}

func printScaleOutPlan(out io.Writer, topo *topology.ClusterTopology, edition topology.ClusterEdition, version string, units []scaleOutUnit) {
	fmt.Fprintf(out, "Arcus cluster %q will be scaled out (edition: %s, version: %s)\n\n", topo.ServiceCode, edition, version)
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if edition == topology.EnterpriseEdition {
		fmt.Fprint(w, "GROUP\tROLE\t")
	}
	fmt.Fprintln(w, "ADDRESS\tDIRECTORY\tACTION")
	for _, unit := range units {
		action := "add"
		if unit.AlreadyAdded {
			action = "skip"
		}
		for _, server := range unit.Servers {
			if edition == topology.EnterpriseEdition {
				fmt.Fprintf(w, "%s\t%s\t", server.Group.Name, server.Group.Role)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", server.Address, memcachedInstallPath(topo.Path, version), action)
		}
	}
	w.Flush()
	fmt.Fprintln(out, "\nAttention:")
	fmt.Fprintln(out, "  1. If the topology is not what you expected, check your yaml file.")
	fmt.Fprintln(out, "  2. Please confirm there is no port/directory conflicts in same host.")
	fmt.Fprintln(out, "  3. Adding cache nodes redistributes keys and can cause cache misses. Targets are added without a pause.")
}

func installScaleOutServers(servers []topology.CacheServer, basePath, version string, edition topology.ClusterEdition) error {
	archive, err := ensureDownloaded(version, edition)
	if err != nil {
		return fmt.Errorf("download cache server %s: %w", version, err)
	}
	_, err = installServers(servers, basePath, version, archive, edition)
	return err
}

func (s *scaleOut) addAll(units []scaleOutUnit) error {
	for _, unit := range units {
		if unit.AlreadyAdded {
			continue
		}
		fmt.Printf("Adding %s...\n", unit.Name)
		if err := s.addUnit(unit); err != nil {
			s.failed = unit.Name
			return fmt.Errorf("scale-out %s: %w", unit.Name, err)
		}
		s.completed = append(s.completed, unit.Name)
	}
	return nil
}

func (s *scaleOut) addUnit(unit scaleOutUnit) error {
	// Recheck immediately before registration to catch intervening changes.
	if err := checkScaleOutRegistration(s.topo, unit.Servers, s.edition); err != nil {
		return fmt.Errorf("check registration: %w", err)
	}
	unitTopo := *s.topo
	unitTopo.Servers = unit.Servers
	if err := registerZNodes(&unitTopo, s.edition); err != nil {
		return fmt.Errorf("register ZNodes: %w", err)
	}
	for _, server := range unit.Servers {
		if err := s.startIfNotRunning(server); err != nil {
			return err
		}
		// The daemon returns before joining ZooKeeper. Let the master join
		// first so the slave cannot win the initial master election.
		if server.IsMaster() {
			if err := s.waitJoined([]topology.CacheServer{server}); err != nil {
				return fmt.Errorf("wait for master %s to join: %w", server.Address, err)
			}
		}
	}
	if err := s.waitJoined(unit.Servers); err != nil {
		return fmt.Errorf("verify cluster membership and replication: %w", err)
	}
	if err := s.saveAdded(unit.Servers); err != nil {
		return fmt.Errorf("save topology and metadata: %w", err)
	}
	return nil
}

func (s *scaleOut) startIfNotRunning(server topology.CacheServer) error {
	running, err := processRunning(server.Host(), pidFilePath(server.Address, s.topo.Path, s.version))
	if err != nil {
		return err
	}
	if running {
		// A previous attempt may have started this node before a later step failed.
		fmt.Printf("  %s: process already running, checking readiness\n", server.Address)
		return nil
	}
	if _, err := probeCacheVersion(server); err == nil {
		return fmt.Errorf("cache port %s already responds without the expected process; check its owner before retrying", server.Address)
	}
	return startServer(server, s.topo, s.version)
}

func (s *scaleOut) waitJoined(servers []topology.CacheServer) error {
	for _, server := range servers {
		if err := waitUntil(server.Address+" to run "+s.version, nodeReadyTimeout, func() (string, error) {
			running, err := probeCacheVersion(server)
			if err != nil {
				return err.Error(), nil
			}
			if running != s.version {
				return "running version " + running, nil
			}
			return "", nil
		}); err != nil {
			return err
		}
	}
	if err := waitUntil("new cache nodes to join cache_list", nodeReadyTimeout, func() (string, error) {
		list, err := readCacheList(s.topo, s.edition)
		if err != nil {
			return err.Error(), nil
		}
		return scaleOutMembershipReason(list, servers, s.edition), nil
	}); err != nil {
		return err
	}
	if s.edition == topology.EnterpriseEdition && len(servers) == 2 {
		return waitGroupRoles("replication sync", replicationSyncTimeout, servers[0], servers[1])
	}
	return nil
}

func (s *scaleOut) saveAdded(servers []topology.CacheServer) error {
	nextMeta := *s.meta
	nextMeta.NodeVersions = maps.Clone(s.meta.NodeVersions)
	if nextMeta.NodeVersions == nil {
		nextMeta.NodeVersions = make(map[string]string)
	}
	for _, server := range servers {
		nextMeta.NodeVersions[server.Address] = s.version
	}
	nextTopo := *s.topo
	nextTopo.Servers = append(slices.Clone(s.topo.Servers), servers...)
	// Write versions first. If the second write fails, the saved topology still
	// has all of its versions and the same input can finish this addition on retry.
	if err := store.SaveClusterMeta(&nextMeta); err != nil {
		return fmt.Errorf("record joined cache nodes in meta.yml: %w", err)
	}
	if err := store.SaveClusterTopology(s.topo.ServiceCode, &nextTopo); err != nil {
		return fmt.Errorf("cache nodes have joined but topology.yml could not be saved: %w; retry with the same scale-out file", err)
	}
	s.meta = &nextMeta
	s.topo = &nextTopo
	return nil
}

func (s *scaleOut) printStopped(out io.Writer, units []scaleOutUnit, cause error) {
	var notStarted []string
	for _, unit := range units {
		if !unit.AlreadyAdded && unit.Name != s.failed && !slices.Contains(s.completed, unit.Name) {
			notStarted = append(notStarted, unit.Name)
		}
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Stopped. Completed work is not rolled back.")
	fmt.Fprintf(out, "  Completed:   %s\n", orDash(strings.Join(s.completed, ", ")))
	fmt.Fprintf(out, "  Failed:      %s\n", orDash(s.failed))
	fmt.Fprintf(out, "  Not started: %s\n", orDash(strings.Join(notStarted, ", ")))
	fmt.Fprintf(out, "Cause: %v\n", cause)
	fmt.Fprintln(out, "Check the cache node logs, ZooKeeper mappings and local metadata, fix the cause, then run the same command with the same file. Saved additions are skipped.")
	fmt.Fprintln(out, "Do not remove shared installation directories or stop cache nodes that have already joined.")
	for _, unit := range units {
		if unit.Name == s.failed {
			fmt.Fprintf(out, "To give up %s instead, stop its cache nodes and remove its ZNodes:\n", unit.Name)
			fmt.Fprintf(out, "  %s\n", strings.Join(scaleOutZNodes(s.topo, s.edition, unit), ", "))
		}
	}
}
