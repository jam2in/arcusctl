package zk

import (
	"cmp"
	"fmt"
	"maps"
	"net"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/jam2in/arcusctl/internal/topology"
)

type scaleOutPlan struct {
	Targets       []topology.ZKServer
	AlreadyAdded  []int
	ConfigVersion int64
}

func checkScaleOut(
	servers []topology.ZKServer,
	joining []topology.ZKServer,
	membership membershipSnapshot,
) (scaleOutPlan, error) {
	if err := checkScaleOutConflicts(servers, joining); err != nil {
		return scaleOutPlan{}, err
	}
	if err := checkScaleOutMembership(servers, membership); err != nil {
		return scaleOutPlan{}, err
	}

	declared := make(map[int]bool, len(servers))
	for _, server := range servers {
		declared[server.MyID] = true
	}

	ordered := slices.SortedFunc(slices.Values(joining), func(a, b topology.ZKServer) int {
		return cmp.Compare(a.MyID, b.MyID)
	})

	plan := scaleOutPlan{ConfigVersion: membership.Version}
	for _, server := range ordered {
		if declared[server.MyID] {
			plan.AlreadyAdded = append(plan.AlreadyAdded, server.MyID)
			continue
		}

		plan.Targets = append(plan.Targets, server)
	}

	return plan, nil
}

func checkScaleOutConflicts(
	servers []topology.ZKServer,
	joining []topology.ZKServer,
) error {
	declared := make(map[int]topology.ZKServer, len(servers))
	addresses := make(map[string]int, len(servers))
	ports := make(map[string]int)

	for _, server := range servers {
		declared[server.MyID] = server
		addresses[server.Address] = server.MyID
		endpoints, err := serverPortAddresses(server)
		if err != nil {
			return err
		}
		for _, endpoint := range endpoints {
			ports[endpoint] = server.MyID
		}
	}

	for _, server := range joining {
		if existing, ok := declared[server.MyID]; ok {
			if existing.Address != server.Address || !sameScaleOutConfig(existing.Config, server.Config) {
				return fmt.Errorf(
					"myid=%d has different settings in the scale-out input than in the stored topology;\n"+
						"check the input address and config against the stored topology",
					server.MyID,
				)
			}
			continue
		}

		if myID, exists := addresses[server.Address]; exists {
			return fmt.Errorf(
				"address %s is already assigned to myid=%d in the stored topology;\n"+
					"use a different address for myid=%d",
				server.Address, myID, server.MyID,
			)
		}

		endpoints, err := serverPortAddresses(server)
		if err != nil {
			return err
		}
		for _, endpoint := range endpoints {
			if myID, exists := ports[endpoint]; exists {
				return fmt.Errorf(
					"myid=%d cannot use %s: port already assigned to myid=%d;\n"+
						"use different ports in the scale-out input",
					server.MyID, endpoint, myID,
				)
			}
			ports[endpoint] = server.MyID
		}
	}

	return nil
}

func sameScaleOutConfig(a, b *topology.ZKConfig) bool {
	if a == nil || b == nil {
		return a == b
	}
	if !maps.Equal(a.Properties, b.Properties) {
		return false
	}

	left, right := *a, *b
	left.Properties, right.Properties = nil, nil
	return reflect.DeepEqual(left, right)
}

func serverPortAddresses(server topology.ZKServer) ([3]string, error) {
	var endpoints [3]string
	parts := strings.Split(server.Address, ":")
	if len(parts) != 4 {
		return endpoints, fmt.Errorf("myid=%d: invalid ZooKeeper address %q", server.MyID, server.Address)
	}

	for i, value := range parts[1:] {
		port, err := strconv.Atoi(value)
		if err != nil || port < 1 || port > 65535 {
			return endpoints, fmt.Errorf("myid=%d: invalid port %q in address %q", server.MyID, value, server.Address)
		}
		endpoints[i] = net.JoinHostPort(strings.ToLower(parts[0]), strconv.Itoa(port))
	}
	return endpoints, nil
}

func checkScaleOutMembership(
	servers []topology.ZKServer,
	membership membershipSnapshot,
) error {
	expected := make(map[int]topology.ZKServer, len(servers))
	for _, server := range servers {
		expected[server.MyID] = server
	}

	for _, myID := range slices.Sorted(maps.Keys(membership.Members)) {
		member := membership.Members[myID]
		server, ok := expected[myID]
		if !ok {
			return fmt.Errorf(
				"myid=%d (%s) is in the ensemble membership but not in the stored topology;\n"+
					"check the ensemble with arcusctl zk status and resolve the mismatch before retrying",
				myID, memberAddress(member),
			)
		}
		if !member.matchesServer(server) {
			return fmt.Errorf(
				"myid=%d has a different address in the ensemble membership (%s) than expected (%s);\n"+
					"check the ensemble with arcusctl zk status",
				myID, memberAddress(member), server.Address,
			)
		}
	}

	for _, server := range servers {
		if _, ok := membership.Members[server.MyID]; !ok {
			return fmt.Errorf(
				"myid=%d on %s is in the stored topology but not in the ensemble membership;\n"+
					"check the ensemble with arcusctl zk status",
				server.MyID, server.Host(),
			)
		}
	}

	return nil
}
