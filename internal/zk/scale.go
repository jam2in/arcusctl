package zk

import (
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func loadClusterZooKeepers() (map[string]string, error) {
	serviceCodes, err := store.ListCluster()
	if err != nil {
		return nil, fmt.Errorf("list Arcus clusters: %w", err)
	}

	zooKeeperByServiceCode := map[string]string{}
	for _, serviceCode := range serviceCodes {
		clusterTopo, err := store.LoadClusterTopology(serviceCode)
		if err != nil {
			return nil, fmt.Errorf("load topology of Arcus cluster %q: %w", serviceCode, err)
		}
		zooKeeperByServiceCode[serviceCode] = clusterTopo.ZooKeeper
	}

	return zooKeeperByServiceCode, nil
}

func serviceCodesUsing(
	zooKeeperByServiceCode map[string]string,
	servers []topology.ZKServer,
) []string {
	addresses := map[string]bool{}
	for _, server := range servers {
		host, clientPort, _, _ := server.ParseAddress()
		addresses[net.JoinHostPort(host, clientPort)] = true
	}

	var serviceCodes []string
	for serviceCode, zooKeeper := range zooKeeperByServiceCode {
		for _, address := range strings.Split(zooKeeper, ",") {
			if addresses[strings.TrimSpace(address)] {
				serviceCodes = append(serviceCodes, serviceCode)
				break
			}
		}
	}

	slices.Sort(serviceCodes)
	return serviceCodes
}

func printSyncZKNotice(servers []topology.ZKServer) {
	zooKeeperByServiceCode, err := loadClusterZooKeepers()
	if err != nil {
		fmt.Printf("Could not check which Arcus clusters require sync-zk: %v\n", err)
		return
	}

	serviceCodes := serviceCodesUsing(zooKeeperByServiceCode, servers)
	if len(serviceCodes) == 0 {
		fmt.Println("No matching Arcus clusters deployed by arcusctl were found.")
		return
	}

	fmt.Println("To update the saved ZooKeeper addresses, run:")
	fmt.Printf("  arcusctl cluster sync-zk %s\n", strings.Join(serviceCodes, ","))
}
