package cluster

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

type upgrader struct {
	topo      *topology.ClusterTopology
	edition   topology.ClusterEdition
	meta      *store.ClusterMeta
	version   string
	reversed  []string
	completed []string
	failed    string
}

func (u *upgrader) upgradeAll(steps []upgradeStep) error {
	if u.edition == topology.CommunityEdition {
		changing := stepsChangingVersion(steps)
		for i, step := range changing {
			fmt.Printf("[%d/%d] %s: changing %s -> %s\n",
				i+1, len(changing), step.Server.Address, step.Current, u.version)
			if err := u.upgradeNode(step); err != nil {
				return err
			}
		}
		return nil
	}

	groups := groupsToProcess(steps, u.reversed)
	for i, group := range groups {
		name := group[0].Server.Group.Name
		fmt.Printf("[%d/%d] group %s: changing to %s\n", i+1, len(groups), name, u.version)
		if err := u.upgradeGroup(group); err != nil {
			if u.failed == "" {
				u.failed = "group " + name
			}
			return fmt.Errorf("group %q: %w", name, err)
		}
	}
	return nil
}

func groupsToProcess(steps []upgradeStep, reversed []string) [][]upgradeStep {
	var groups [][]upgradeStep
	for _, group := range groupSteps(steps) {
		if len(stepsChangingVersion(group)) > 0 || slices.Contains(reversed, group[0].Server.Group.Name) {
			groups = append(groups, group)
		}
	}
	return groups
}

func (u *upgrader) upgradeNode(step upgradeStep) (err error) {
	server := step.Server
	address := server.Address

	defer func() {
		if err != nil {
			u.failed = address
			return
		}
		u.completed = append(u.completed, address)
	}()

	recordedVersion := u.meta.NodeVersions[address]
	pidFile := pidFilePath(address, u.topo.Path, recordedVersion)

	// stopServer succeeds without a pid file, so check it first; otherwise the
	// node keeps running while the exit check below passes.
	running, err := processRunning(server.Host(), pidFile)
	if err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}
	if !running {
		return fmt.Errorf(
			"upgrade %s: no running process found by pid file %s on %s, though the cache node responds; "+
				"check that it was started by arcusctl with version %s recorded in meta.yaml",
			address, pidFile, server.Host(), recordedVersion,
		)
	}

	fmt.Printf("  %s: stopping %s...\n", address, recordedVersion)
	if err := stopServer(server, u.topo.Path, recordedVersion); err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}

	err = waitUntil(fmt.Sprintf("%s to exit", address), processExitTimeout, func() (string, error) {
		running, err := processRunning(server.Host(), pidFile)
		if err != nil {
			return "", err
		}
		if running {
			return "process still running", nil
		}
		return "", nil
	})
	if err != nil {
		return fmt.Errorf("upgrade %s: stop %s: %w", address, recordedVersion, err)
	}

	// The ephemeral znode of the stopped process may outlive it for a while;
	// the join check below must not pass on it.
	if err := u.waitCacheListEntry(address, false); err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}

	fmt.Printf("  %s: starting %s...\n", address, u.version)
	if err := startServer(server, u.topo, u.version); err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}

	// Recording right after start keeps meta.yaml matching the binary that runs
	// even if a later check fails.
	u.meta.NodeVersions[address] = u.version
	if err := store.SaveClusterMeta(u.meta); err != nil {
		return fmt.Errorf(
			"upgrade %s: started %s but cannot record it in meta.yaml: %w; "+
				"run the same command again to record it",
			address, u.version, err,
		)
	}

	err = waitUntil(fmt.Sprintf("%s to run %s", address, u.version), nodeReadyTimeout, func() (string, error) {
		running, err := probeCacheVersion(server)
		if err != nil {
			return err.Error(), nil
		}
		if running != u.version {
			return fmt.Sprintf("running version %s", running), nil
		}
		return "", nil
	})
	if err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}

	if err := u.waitCacheListEntry(address, true); err != nil {
		return fmt.Errorf("upgrade %s: %w", address, err)
	}

	return nil
}

func (u *upgrader) waitCacheListEntry(address string, joined bool) error {
	change, unmetReason := "leave", "still in cache_list"
	if joined {
		change, unmetReason = "join", "not in cache_list"
	}

	description := fmt.Sprintf("%s to %s cache_list", address, change)
	return waitUntil(description, nodeReadyTimeout, func() (string, error) {
		list, err := readCacheList(u.topo, u.edition)
		if err != nil {
			return err.Error(), nil
		}
		if _, listed := list.Nodes[address]; listed != joined {
			return unmetReason, nil
		}
		return "", nil
	})
}

func (u *upgrader) upgradeGroup(group []upgradeStep) error {
	masterStep, slaveStep := splitGroup(group)
	if slaveStep == nil {
		return u.upgradeNode(masterStep)
	}
	topologyMaster, topologySlave := masterStep.Server, slaveStep.Server

	roles, unsyncedReason, err := readGroupRoles(topologyMaster, topologySlave)
	if err != nil {
		return fmt.Errorf("read replication roles: %w", err)
	}
	switch roles {
	case rolesUnsynced:
		return fmt.Errorf(
			"group is not synced as topology says (%s); "+
				"restore master %s and slave %s with 'replication switchover' on the current master, "+
				"or wait for replication to catch up, then run the command again",
			unsyncedReason, topologyMaster.Address, topologySlave.Address,
		)
	case rolesReversed:
		fmt.Printf("  %s: roles are reversed from the topology; switching back to %s...\n",
			topologySlave.Address, topologyMaster.Address)
		if err := switchover(topologySlave, topologyMaster); err != nil {
			return err
		}
	}

	if slaveStep.changesVersion() {
		if err := u.upgradeNode(*slaveStep); err != nil {
			return err
		}
		if err := waitGroupRoles("replication sync", replicationSyncTimeout, topologyMaster, topologySlave); err != nil {
			return err
		}
	}

	if !masterStep.changesVersion() {
		return nil
	}

	fmt.Printf("  %s: switching over to %s...\n", topologyMaster.Address, topologySlave.Address)
	if err := switchover(topologyMaster, topologySlave); err != nil {
		return err
	}
	if err := u.upgradeNode(masterStep); err != nil {
		return err
	}
	if err := waitGroupRoles("replication sync", replicationSyncTimeout, topologySlave, topologyMaster); err != nil {
		return err
	}

	fmt.Printf("  %s: switching back to %s...\n", topologySlave.Address, topologyMaster.Address)
	return switchover(topologySlave, topologyMaster)
}

func findReversedGroups(steps []upgradeStep) []string {
	var reversed []string
	for _, group := range groupSteps(steps) {
		masterStep, slaveStep := splitGroup(group)
		if slaveStep == nil {
			continue
		}

		// A query error is not reported here: upgradeGroup reads the roles
		// again right before changing the group and stops with the error.
		roles, _, err := readGroupRoles(masterStep.Server, slaveStep.Server)
		if err == nil && roles == rolesReversed {
			reversed = append(reversed, masterStep.Server.Group.Name)
		}
	}
	return reversed
}

func switchover(master, slave topology.CacheServer) error {
	if err := requestSwitchover(master); err != nil {
		return err
	}
	return waitGroupRoles("switchover", switchoverTimeout, slave, master)
}

func waitGroupRoles(
	what string,
	timeout time.Duration,
	master, slave topology.CacheServer,
) error {
	description := fmt.Sprintf("%s (master %s, slave %s)", what, master.Address, slave.Address)
	err := waitUntil(description, timeout, func() (string, error) {
		reason, err := groupUnsyncedReason(master, slave)
		if err != nil {
			return err.Error(), nil
		}
		return reason, nil
	})
	if err != nil {
		return fmt.Errorf("wait for %s: %w", what, err)
	}
	return nil
}

func splitGroup(group []upgradeStep) (master upgradeStep, slave *upgradeStep) {
	for i, step := range group {
		if step.Server.IsMaster() {
			master = step
		} else {
			slave = &group[i]
		}
	}
	return master, slave
}

func groupSteps(steps []upgradeStep) [][]upgradeStep {
	var groups [][]upgradeStep
	indexByName := map[string]int{}
	for _, step := range steps {
		name := step.Server.Group.Name
		index, ok := indexByName[name]
		if !ok {
			index = len(groups)
			indexByName[name] = index
			groups = append(groups, nil)
		}
		groups[index] = append(groups[index], step)
	}
	return groups
}

func processRunning(host string, pidFile string) (bool, error) {
	err := ssh.Run(host, processRunningCommand(pidFile))
	if err == nil {
		return true, nil
	}

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
		return false, nil
	}
	return false, fmt.Errorf("check process on %s: %w", host, err)
}

func (u *upgrader) printStopped(out io.Writer, changing []upgradeStep, cause error) {
	var notStarted []string
	for _, step := range changing {
		address := step.Server.Address
		if address != u.failed && !slices.Contains(u.completed, address) {
			notStarted = append(notStarted, address)
		}
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Stopped. Completed work is not rolled back.")
	fmt.Fprintf(out, "  Completed:   %s\n", orDash(strings.Join(u.completed, ", ")))
	fmt.Fprintf(out, "  Failed:      %s\n", orDash(u.failed))
	fmt.Fprintf(out, "  Not started: %s\n", orDash(strings.Join(notStarted, ", ")))
	fmt.Fprintf(out, "Cause: %v\n", cause)
	fmt.Fprintf(out, "Check 'arcusctl cluster status %s', fix the cause, and run the same command again.\n", u.topo.ServiceCode)
	fmt.Fprintf(out, "Cache nodes already running %s are skipped.\n", u.version)
	if u.edition == topology.EnterpriseEdition {
		fmt.Fprintln(out, "If a switchover was done, group roles may differ from the topology; the same command switches them back.")
	}
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
