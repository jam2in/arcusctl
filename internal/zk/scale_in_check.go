package zk

import (
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"

	"github.com/jam2in/arcusctl/internal/topology"
)

type scaleInTarget struct {
	Server       topology.ZKServer
	InMembership bool
	Mode         string
	Unreachable  bool
}

type scaleInPlan struct {
	Targets        []scaleInTarget
	AlreadyRemoved []int
	Leaving        []int
	ConfigVersion  int64
}

func validateNodeIDs(myIDs []int) error {
	seen := map[int]bool{}
	for _, myID := range myIDs {
		if myID <= 0 {
			return fmt.Errorf("--node: myid must be a positive number, got %d", myID)
		}
		if seen[myID] {
			return fmt.Errorf("--node: myid %d is given more than once", myID)
		}
		seen[myID] = true
	}

	return nil
}
func checkScaleIn(
	servers []topology.ZKServer,
	membership membershipSnapshot,
	probes []serverProbe,
	unreachable map[string]bool,
	myIDs []int,
) (scaleInPlan, error) {
	if err := checkMembershipMatchesTopology(servers, membership, myIDs); err != nil {
		return scaleInPlan{}, err
	}

	declared := make(map[int]topology.ZKServer, len(servers))
	for _, server := range servers {
		declared[server.MyID] = server
	}
	probed := make(map[int]serverProbe, len(probes))
	for _, probe := range probes {
		probed[probe.MyID] = probe
	}

	plan := scaleInPlan{ConfigVersion: membership.Version}
	for _, myID := range slices.Sorted(slices.Values(myIDs)) {
		server, inTopology := declared[myID]
		if !inTopology {
			plan.AlreadyRemoved = append(plan.AlreadyRemoved, myID)
			continue
		}

		probe := probed[myID]
		_, inMembership := membership.Members[myID]
		target := scaleInTarget{
			Server:       server,
			InMembership: inMembership,
			Mode:         serverMode(probe),
			Unreachable:  unreachable[server.Host()],
		}

		if target.Unreachable && probe.Err == nil {
			return scaleInPlan{}, fmt.Errorf(
				"ZooKeeper myid=%d on %s cannot be reached over SSH but still answers on its client port, "+
					"so it cannot be stopped;\nrestore SSH access to %s and retry",
				myID, server.Host(), server.Host(),
			)
		}

		if inMembership {
			plan.Leaving = append(plan.Leaving, myID)
		}
		plan.Targets = append(plan.Targets, target)
	}

	if len(plan.Leaving) > 0 {
		if err := checkQuorum(membership, plan.Leaving, probed); err != nil {
			return scaleInPlan{}, err
		}
	}

	return plan, nil
}

func checkMembershipMatchesTopology(
	servers []topology.ZKServer,
	membership membershipSnapshot,
	myIDs []int,
) error {
	declared := make(map[int]topology.ZKServer, len(servers))
	for _, server := range servers {
		declared[server.MyID] = server
	}

	for _, myID := range slices.Sorted(maps.Keys(membership.Members)) {
		member := membership.Members[myID]
		server, inTopology := declared[myID]
		if !inTopology {
			return fmt.Errorf(
				"myid=%d (%s) is in the ensemble membership but not in the stored topology;\n"+
					"check the ensemble with arcusctl zk status",
				myID, memberAddress(member),
			)
		}
		if !member.matchesServer(server) {
			return fmt.Errorf(
				"myid=%d has a different address in the ensemble membership (%s) than in the stored topology (%s);\n"+
					"check the ensemble with arcusctl zk status",
				myID, memberAddress(member), server.Address,
			)
		}
	}

	for _, server := range servers {
		_, inMembership := membership.Members[server.MyID]
		if !inMembership && !slices.Contains(myIDs, server.MyID) {
			return fmt.Errorf(
				"myid=%d on %s is in the stored topology but not in the ensemble membership;\n"+
					"check the ensemble with arcusctl zk status, or include myid %d in --node to clean it up",
				server.MyID, server.Host(), server.MyID,
			)
		}
	}

	return nil
}

func checkQuorum(
	membership membershipSnapshot,
	leaving []int,
	probed map[int]serverProbe,
) error {
	total := len(membership.Members)
	quorum := total/2 + 1
	remaining := total - len(leaving)

	if remaining < quorum {
		return fmt.Errorf(
			"removing %d of %d servers leaves %d, but at least %d must remain to keep the quorum",
			len(leaving), total, remaining, quorum,
		)
	}

	for _, myID := range slices.Sorted(maps.Keys(membership.Members)) {
		if slices.Contains(leaving, myID) {
			continue
		}
		if mode := serverMode(probed[myID]); mode != "leader" && mode != "follower" {
			return fmt.Errorf(
				"ZooKeeper myid=%d on %s stays in the ensemble but is not serving;\n"+
					"start or repair it (see arcusctl zk status), or include myid %d in --node to remove it together",
				myID, membership.Members[myID].Host, myID,
			)
		}
	}

	return nil
}

func serverMode(probe serverProbe) string {
	if probe.Err != nil {
		return "-"
	}
	return probe.Mntr.Mode
}

func emptiedHosts(servers []topology.ZKServer, targets []scaleInTarget) []string {
	removing := map[int]bool{}
	for _, target := range targets {
		removing[target.Server.MyID] = true
	}

	staying := map[string]bool{}
	for _, server := range servers {
		if !removing[server.MyID] {
			staying[server.Host()] = true
		}
	}

	var hosts []string
	for _, target := range targets {
		host := target.Server.Host()
		if !staying[host] && !slices.Contains(hosts, host) {
			hosts = append(hosts, host)
		}
	}

	slices.Sort(hosts)
	return hosts
}

func serviceCodesUsing(
	zooKeeperByServiceCode map[string]string,
	removed []topology.ZKServer,
) []string {
	removedAddresses := map[string]bool{}
	for _, server := range removed {
		host, clientPort, _, _ := server.ParseAddress()
		removedAddresses[net.JoinHostPort(host, clientPort)] = true
	}

	var serviceCodes []string
	for serviceCode, zooKeeper := range zooKeeperByServiceCode {
		for _, address := range strings.Split(zooKeeper, ",") {
			if removedAddresses[strings.TrimSpace(address)] {
				serviceCodes = append(serviceCodes, serviceCode)
				break
			}
		}

	}

	slices.Sort(serviceCodes)
	return serviceCodes
}
