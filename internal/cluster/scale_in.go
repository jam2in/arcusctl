package cluster

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

// scaleInTarget is one unit of removal: a cache node in a community cluster,
// or every cache node of a group in an enterprise cluster.
type scaleInTarget struct {
	Name    string
	Servers []topology.CacheServer
}

type installLocation struct {
	Host string
	Path string
}

type scaleIn struct {
	topo               *topology.ClusterTopology
	edition            topology.ClusterEdition
	meta               *store.ClusterMeta
	purge              bool
	otherInstallations map[installLocation]string
	completed          []string
	failed             string
}

func ScaleIn(serviceCode string, nodeAddresses []string, groupNames []string, purge bool) error {
	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		return err
	}

	targets, err := selectScaleInTargets(topo, edition, nodeAddresses, groupNames)
	if err != nil {
		return err
	}
	if err := checkRecordedVersions(topo, meta.NodeVersions); err != nil {
		return err
	}
	if err := checkSSHAccess(targets); err != nil {
		return err
	}

	var otherInstallations map[installLocation]string
	if purge {
		otherInstallations, err = loadOtherClusterInstallations(serviceCode)
		if err != nil {
			return err
		}
	}

	printScaleInPlan(os.Stdout, serviceCode, edition, targets, purge)
	if !internal.Confirm("Proceed with scale-in? (y/N): ") {
		fmt.Println("Aborted.")
		return nil
	}

	s := &scaleIn{
		topo:               topo,
		edition:            edition,
		meta:               meta,
		purge:              purge,
		otherInstallations: otherInstallations,
	}
	if err := s.removeAll(targets); err != nil {
		s.printStopped(os.Stdout, targets, err)
		return err
	}

	fmt.Printf("Arcus cluster %q scaled in.\n", serviceCode)
	return nil
}

func checkSSHAccess(targets []scaleInTarget) error {
	var servers []topology.CacheServer
	for _, target := range targets {
		servers = append(servers, target.Servers...)
	}

	for _, host := range distinctHosts(servers) {
		reachable, err := ssh.Reachable(host)
		if err != nil {
			return err
		}
		if !reachable {
			return fmt.Errorf("cannot access %s over SSH; restore SSH access and retry", host)
		}
	}
	return nil
}

// Unlike sharingCluster, which skips clusters it cannot read, --purge in
// scale-in stops: an unreadable cluster may share the installation.
func loadOtherClusterInstallations(serviceCode string) (map[installLocation]string, error) {
	names, err := store.ListCluster()
	if err != nil {
		return nil, err
	}

	installations := map[installLocation]string{}
	for _, name := range names {
		if name == serviceCode {
			continue
		}

		meta, topo, _, err := loadCluster(name)
		if err != nil {
			return nil, fmt.Errorf("cannot check installations shared with cluster %q; fix its metadata or run without --purge: %w", name, err)
		}
		for _, server := range topo.Servers {
			version := meta.NodeVersions[server.Address]
			if !versionPattern.MatchString(version) {
				return nil, fmt.Errorf("cannot check installations shared with cluster %q: invalid version %q recorded for %s; fix its meta.yml or run without --purge", name, version, server.Address)
			}
			installations[installLocation{Host: server.Host(), Path: memcachedInstallPath(topo.Path, version)}] = name
		}
	}
	return installations, nil
}

func printScaleInPlan(
	out io.Writer,
	serviceCode string,
	edition topology.ClusterEdition,
	targets []scaleInTarget,
	purge bool,
) {
	fmt.Fprintf(out, "Arcus cluster %q will be scaled in (edition: %s)\n\n", serviceCode, edition)

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	if edition == topology.EnterpriseEdition {
		fmt.Fprint(w, "GROUP\tROLE\t")
	}
	fmt.Fprintln(w, "ADDRESS\tACTION")
	for _, target := range targets {
		for _, server := range target.Servers {
			if edition == topology.EnterpriseEdition {
				fmt.Fprintf(w, "%s\t%s\t", server.Group.Name, server.Group.Role)
			}
			fmt.Fprintf(w, "%s\tremove\n", server.Address)
		}
	}
	w.Flush()

	fmt.Fprintln(out, "\nAttention: removal redistributes keys and causes cache misses. Targets are processed without a wait between them.")
	if edition == topology.EnterpriseEdition {
		fmt.Fprintln(out, "Within a group, the cache node that is slave in cache_list at the time is stopped first.")
	}
	if purge {
		fmt.Fprintln(out, "--purge removes installations only when no remaining cache node uses them.")
	}
	fmt.Fprintln(out)
}

func (s *scaleIn) removeAll(targets []scaleInTarget) error {
	for i, target := range targets {
		fmt.Printf("[%d/%d] %s: removing...\n", i+1, len(targets), target.Name)
		if err := s.removeTarget(target); err != nil {
			s.failed = target.Name
			return fmt.Errorf("scale-in %s: %w", target.Name, err)
		}
		s.completed = append(s.completed, target.Name)
	}
	return nil
}

func (s *scaleIn) removeTarget(target scaleInTarget) error {
	servers := target.Servers
	if s.edition == topology.EnterpriseEdition {
		list, err := readCacheList(s.topo, s.edition)
		if err != nil {
			return err
		}
		servers = liveSlaveFirst(servers, list)
	}

	for _, server := range servers {
		if err := s.stopAndWaitExit(server); err != nil {
			return err
		}
	}
	if err := s.waitLeftCluster(target); err != nil {
		return err
	}
	if err := unregisterTargetZNodes(s.topo, s.edition, target); err != nil {
		return err
	}

	remaining := topologyWithout(s.topo, target)
	if s.purge {
		if err := s.removeUnusedInstallations(target, remaining); err != nil {
			return err
		}
	}
	return s.saveRemaining(target, remaining)
}

func (s *scaleIn) stopAndWaitExit(server topology.CacheServer) error {
	version := s.meta.NodeVersions[server.Address]
	pidFile := pidFilePath(server.Address, s.topo.Path, version)

	// A crashed cache node leaves its pid file behind, and the pid in it may
	// now belong to another process; kill only a cache node still running.
	running, err := processRunning(server.Host(), pidFile)
	if err != nil {
		return err
	}
	if !running {
		fmt.Printf("  %s: not running, skipping stop\n", server.Address)
		return nil
	}

	if err := stopServer(server, s.topo.Path, version); err != nil {
		return err
	}

	// stopServer does nothing without a pid file; a cache node still running
	// then fails this check instead of passing silently.
	return waitUntil(fmt.Sprintf("%s to exit", server.Address), processExitTimeout, func() (string, error) {
		running, err := processRunning(server.Host(), pidFile)
		if err != nil {
			return "", err
		}
		if running {
			return "process still running", nil
		}
		return "", nil
	})
}

func (s *scaleIn) waitLeftCluster(target scaleInTarget) error {
	conn, err := internal.ConnectZooKeeper(s.topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	groupPath := path.Join(rootForEdition(s.edition), internal.ZPATH_GROUP_LIST, s.topo.ServiceCode, target.Name)
	return waitUntil(fmt.Sprintf("%s to leave the cluster", target.Name), nodeReadyTimeout, func() (string, error) {
		list, err := readCacheListWith(conn, s.topo, s.edition)
		if err != nil {
			return err.Error(), nil
		}
		for _, server := range target.Servers {
			if _, listed := list.Nodes[server.Address]; listed {
				return server.Address + " still in cache_list", nil
			}
		}

		if s.edition == topology.CommunityEdition {
			return "", nil
		}
		// group_list holds an ephemeral entry for each running member of the group.
		members, _, err := conn.Children(groupPath)
		if err != nil && !errors.Is(err, zk.ErrNoNode) {
			return fmt.Sprintf("read %s: %v", groupPath, err), nil
		}
		if len(members) > 0 {
			return "members still in group_list", nil
		}
		return "", nil
	})
}

func (s *scaleIn) removeUnusedInstallations(target scaleInTarget, remaining *topology.ClusterTopology) error {
	leaving := &topology.ClusterTopology{Path: s.topo.Path, Servers: target.Servers}

	for _, host := range distinctHosts(target.Servers) {
		inUse := currentInstallPathOnHost(remaining, s.meta.NodeVersions, host)
		for _, installPath := range currentInstallPathOnHost(leaving, s.meta.NodeVersions, host) {
			if slices.Contains(inUse, installPath) {
				fmt.Printf("Skip removing %s on %s: used by a remaining cache node\n", installPath, host)
				continue
			}
			if other, ok := s.otherInstallations[installLocation{Host: host, Path: installPath}]; ok {
				fmt.Printf("Skip removing %s on %s: install path is shared with cluster %q\n", installPath, host, other)
				continue
			}

			fmt.Printf("Removing %s on %s...\n", installPath, host)
			if err := ssh.Run(host, "rm -rf -- "+ssh.Quote(installPath)); err != nil {
				return fmt.Errorf("remove %s on %s: %w", installPath, host, err)
			}
		}
	}
	return nil
}

// topology.yml is saved first: if meta.yml then fails, only stale version
// entries are left, never a cache node without its version.
func (s *scaleIn) saveRemaining(target scaleInTarget, remaining *topology.ClusterTopology) error {
	if err := store.SaveClusterTopology(s.topo.ServiceCode, remaining); err != nil {
		return fmt.Errorf("save topology.yml: %w", err)
	}
	s.topo = remaining

	for _, server := range target.Servers {
		delete(s.meta.NodeVersions, server.Address)
	}
	if err := store.SaveClusterMeta(s.meta); err != nil {
		return fmt.Errorf("topology.yml is updated, but meta.yml still lists %s; remove them from node_versions manually: %w",
			strings.Join(addressesOf(target.Servers), ", "), err)
	}
	return nil
}

func (s *scaleIn) printStopped(out io.Writer, targets []scaleInTarget, cause error) {
	var notStarted []string
	for _, target := range targets {
		if target.Name != s.failed && !slices.Contains(s.completed, target.Name) {
			notStarted = append(notStarted, target.Name)
		}
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Stopped. Completed work is not rolled back.")
	fmt.Fprintf(out, "  Completed:   %s\n", orDash(strings.Join(s.completed, ", ")))
	fmt.Fprintf(out, "  Failed:      %s\n", orDash(s.failed))
	fmt.Fprintf(out, "  Not started: %s\n", orDash(strings.Join(notStarted, ", ")))
	fmt.Fprintf(out, "Cause: %v\n", cause)
	fmt.Fprintf(out, "Check 'arcusctl cluster status %s', fix the cause, and run the command again with the targets still listed there.\n", s.topo.ServiceCode)
	fmt.Fprintln(out, "Steps already done for the failed target, such as stopping it or removing its ZNodes, are safe to repeat.")
}

// unregisterTargetZNodes deletes only the target's own mapping, unlike
// unregisterZNodes, which deletes whole address nodes when the cluster is
// deleted: another service code may map the same address.
func unregisterTargetZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	target scaleInTarget,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	root := rootForEdition(edition)

	// cache_server_mapping
	for _, server := range target.Servers {
		addressPath := path.Join(root, internal.ZPATH_CACHE_SERVER_MAPPING, server.Address)
		if err := deleteZNodeIfExists(conn, path.Join(addressPath, mappingNodeName(topo, server, edition))); err != nil {
			return err
		}
		if err := deleteZNodeIfExists(conn, addressPath); err != nil && !errors.Is(err, zk.ErrNotEmpty) {
			return err
		}
	}

	// enterprise: group_list
	if edition == topology.EnterpriseEdition {
		groupPath := path.Join(root, internal.ZPATH_GROUP_LIST, topo.ServiceCode, target.Name)
		if err := deleteZNodeIfExists(conn, groupPath); err != nil {
			return err
		}
	}

	return nil
}

func deleteZNodeIfExists(conn *zk.Conn, zpath string) error {
	if err := conn.Delete(zpath, -1); err != nil && !errors.Is(err, zk.ErrNoNode) {
		return fmt.Errorf("delete znode %s: %w", zpath, err)
	}
	return nil
}
