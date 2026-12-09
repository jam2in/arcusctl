package cluster

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/jam2in/arcusctl/internal/topology"
)

const replicationSyncedState = "RUN"

type replicationStats struct {
	Mode  string
	State string
}

func (stats replicationStats) isSynced(mode string) bool {
	return stats.Mode == mode && stats.State == replicationSyncedState
}

func probeReplication(server topology.CacheServer) (replicationStats, error) {
	output, err := runCacheCommand(server, "stats replication")
	if err != nil {
		return replicationStats{}, fmt.Errorf("send stats replication to %s: %w", server.Address, err)
	}

	stats, err := parseReplicationStats(output)
	if err != nil {
		return replicationStats{}, fmt.Errorf("read replication stats of %s: %w", server.Address, err)
	}
	return stats, nil
}

func parseReplicationStats(output string) (replicationStats, error) {
	var stats replicationStats
	ended := false

	for line := range strings.SplitSeq(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "END" {
			ended = true
			break
		}

		fields := strings.Fields(line)
		if len(fields) != 3 || fields[0] != "STAT" {
			continue
		}
		switch fields[1] {
		case "mode":
			stats.Mode = fields[2]
		case "state":
			stats.State = fields[2]
		}
	}

	// A master without a slave connected reports its mode only.
	if !ended || stats.Mode == "" {
		return replicationStats{}, fmt.Errorf(
			"invalid stats replication response %q; check that the cache node is built with replication",
			strings.TrimSpace(output),
		)
	}

	return stats, nil
}

func groupUnsyncedReason(master, slave topology.CacheServer) (string, error) {
	for _, expected := range []struct {
		server topology.CacheServer
		mode   string
	}{{master, "master"}, {slave, "slave"}} {
		stats, err := probeReplication(expected.server)
		if err != nil {
			return "", err
		}
		if reason := stats.unsyncedReason(expected.server.Address, expected.mode); reason != "" {
			return reason, nil
		}
	}
	return "", nil
}

type groupRoles int

const (
	rolesAsTopology groupRoles = iota
	rolesReversed
	rolesUnsynced
)

func groupRolesOf(topologyMaster, topologySlave replicationStats) groupRoles {
	switch {
	case topologyMaster.isSynced("master") && topologySlave.isSynced("slave"):
		return rolesAsTopology
	case topologyMaster.isSynced("slave") && topologySlave.isSynced("master"):
		return rolesReversed
	default:
		return rolesUnsynced
	}
}

func readGroupRoles(
	topologyMaster, topologySlave topology.CacheServer,
) (roles groupRoles, unsyncedReason string, err error) {
	masterStats, err := probeReplication(topologyMaster)
	if err != nil {
		return 0, "", err
	}
	slaveStats, err := probeReplication(topologySlave)
	if err != nil {
		return 0, "", err
	}

	roles = groupRolesOf(masterStats, slaveStats)
	if roles != rolesUnsynced {
		return roles, "", nil
	}
	unsyncedReason = cmp.Or(
		masterStats.unsyncedReason(topologyMaster.Address, "master"),
		slaveStats.unsyncedReason(topologySlave.Address, "slave"),
	)
	return roles, unsyncedReason, nil
}

func (stats replicationStats) unsyncedReason(address, mode string) string {
	switch {
	case stats.isSynced(mode):
		return ""
	case stats.Mode == "master" && stats.State == "":
		return fmt.Sprintf("%s reports mode master with no slave connected", address)
	default:
		return fmt.Sprintf(
			"%s reports mode %s, state %s; want mode %s, state %s",
			address, stats.Mode, stats.State, mode, replicationSyncedState,
		)
	}
}

func requestSwitchover(master topology.CacheServer) error {
	output, err := runCacheCommand(master, "replication switchover")
	if err != nil {
		return fmt.Errorf("send switchover to %s: %w", master.Address, err)
	}

	if err := checkSwitchoverReply(output); err != nil {
		return fmt.Errorf("switchover on %s: %w", master.Address, err)
	}
	return nil
}

func checkSwitchoverReply(output string) error {
	reply := strings.TrimSpace(output)
	if reply != "OK" {
		return fmt.Errorf("unexpected reply %q; check the cache node log", reply)
	}
	return nil
}
