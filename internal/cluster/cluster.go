package cluster

import (
	"fmt"
	"slices"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

func loadCluster(serviceCode string) (
	*store.ClusterMeta,
	*topology.ClusterTopology,
	topology.ClusterEdition,
	error,
) {
	meta, err := store.LoadClusterMeta(serviceCode)
	if err != nil {
		return nil, nil, "", err
	}

	topo, err := store.LoadClusterTopology(serviceCode)
	if err != nil {
		return nil, nil, "", err
	}

	if topo.ServiceCode != serviceCode || meta.ServiceCode != serviceCode {
		return nil, nil, "", fmt.Errorf("saved service code does not match %q", serviceCode)
	}
	if err := topo.Validate(); err != nil {
		return nil, nil, "", fmt.Errorf("invalid saved topology: %w", err)
	}

	edition, err := topo.Edition()
	if err != nil {
		return nil, nil, "", err
	}

	return meta, topo, edition, nil
}

func currentInstallPathOnHost(
	basePath string,
	servers []topology.CacheServer,
	nodeVersions map[string]string,
	host string,
) []string {
	var paths []string
	for _, server := range servers {
		if server.Host() != host {
			continue
		}

		installPath := memcachedInstallPath(basePath, nodeVersions[server.Address])
		if !slices.Contains(paths, installPath) {
			paths = append(paths, installPath)
		}
	}
	return paths
}

func sharingCluster(
	serviceCode string,
	installPath string,
	host string,
) (string, error) {
	registered, err := store.ListCluster()
	if err != nil {
		return "", err
	}

	for _, other := range registered {
		if other == serviceCode {
			continue
		}

		meta, err := store.LoadClusterMeta(other)
		if err != nil {
			continue
		}

		topo, err := store.LoadClusterTopology(other)
		if err != nil {
			continue
		}

		if slices.Contains(currentInstallPathOnHost(topo.Path, topo.Servers, meta.NodeVersions, host), installPath) {
			return other, nil
		}
	}

	return "", nil
}
