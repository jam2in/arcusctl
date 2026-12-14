package cluster

import (
	"errors"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"sync"

	"github.com/jam2in/arcusctl/internal/topology"
)

type cacheProbe struct {
	Server  topology.CacheServer
	Version string
	Err     error
}

func memcachedInstallPath(basePath string, version string) string {
	return path.Join(basePath, version)
}

func pidFilePath(
	serverAddress string,
	topoPath string,
	version string,
) string {
	installPath := memcachedInstallPath(topoPath, version)
	return path.Join(installPath, fmt.Sprintf("memcached-%s.pid", listenPort(serverAddress)))
}

func processRunningCommand(pidFile string) string {
	pattern := fmt.Sprintf("[m]emcached.*-P %s", regexp.QuoteMeta(pidFile))
	return fmt.Sprintf("pgrep -f %q > /dev/null 2>&1", pattern)
}

func listenPort(address string) string {
	parts := strings.SplitN(address, ":", 2)
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

func pickCacheServer(servers []topology.CacheServer, address string) (*topology.CacheServer, error) {
	for i := range servers {
		if servers[i].Address == address {
			return &servers[i], nil
		}
	}
	return nil, fmt.Errorf("cache server %q not found in cluster", address)
}

func serversInGroup(servers []topology.CacheServer, groupName string) []topology.CacheServer {
	var result []topology.CacheServer
	for _, s := range servers {
		if s.Group != nil && s.Group.Name == groupName {
			result = append(result, s)
		}
	}
	return result
}

// serversNamed returns the cache node at the address in a community cluster,
// or the cache nodes of the group in an enterprise cluster.
func serversNamed(
	servers []topology.CacheServer,
	edition topology.ClusterEdition,
	name string,
) []topology.CacheServer {
	if edition == topology.EnterpriseEdition {
		return serversInGroup(servers, name)
	}

	for _, server := range servers {
		if server.Address == name {
			return []topology.CacheServer{server}
		}
	}
	return nil
}

func addressesOf(servers []topology.CacheServer) []string {
	var addresses []string
	for _, server := range servers {
		addresses = append(addresses, server.Address)
	}
	return addresses
}

func masterFirst(servers []topology.CacheServer) []topology.CacheServer {
	return orderByRole(servers, true)
}

func slaveFirst(servers []topology.CacheServer) []topology.CacheServer {
	return orderByRole(servers, false)
}

func orderByRole(servers []topology.CacheServer, masterFirst bool) []topology.CacheServer {
	var master, slave []topology.CacheServer
	for _, server := range servers {
		if server.IsMaster() {
			master = append(master, server)
		} else {
			slave = append(slave, server)
		}
	}

	if masterFirst {
		return append(master, slave...)
	}
	return append(slave, master...)
}

func selectTargets(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	nodeAddress string,
	groupName string,
	order func([]topology.CacheServer) []topology.CacheServer,
) ([]topology.CacheServer, error) {
	if edition == topology.CommunityEdition {
		if groupName != "" {
			return nil, fmt.Errorf("--group is not allowed for community cluster")
		}
		if nodeAddress == "" {
			return topo.Servers, nil
		}

		server, err := pickCacheServer(topo.Servers, nodeAddress)
		if err != nil {
			return nil, err
		}
		return []topology.CacheServer{*server}, nil
	}

	// Enterprise edition
	if nodeAddress != "" {
		return nil, fmt.Errorf("--node is not allowed for enterprise cluster")
	}

	servers := topo.Servers
	if groupName != "" {
		servers = serversInGroup(topo.Servers, groupName)
		if len(servers) == 0 {
			return nil, fmt.Errorf("group %q not found in cluster", groupName)
		}
	}
	return order(servers), nil
}

func distinctHosts(
	servers []topology.CacheServer,
) []string {
	seen := map[string]bool{}
	var hosts []string
	for _, server := range servers {
		host := server.Host()
		if _, ok := seen[host]; !ok {
			seen[host] = true
			hosts = append(hosts, host)
		}
	}

	return hosts
}

// probeCacheServers returns one result per server in input order, including failures.
func probeCacheServers(
	servers []topology.CacheServer,
) []cacheProbe {
	results := make([]cacheProbe, len(servers))

	var wg sync.WaitGroup

	for i, server := range servers {
		wg.Go(func() {
			version, err := probeCacheVersion(server)
			results[i] = cacheProbe{
				Server:  server,
				Version: version,
				Err:     err,
			}
		})
	}

	wg.Wait()

	return results
}

func probeCacheVersion(
	server topology.CacheServer,
) (string, error) {
	output, err := runCacheCommand(server, "version")
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 255 {
			return "", errors.New("SSH connection failed")
		}
		if msg := strings.TrimSpace(output); msg != "" {
			return "", errors.New(msg)
		}
		return "", errors.New("cannot connect to the cache port")
	}

	version, err := parseCacheVersion(output)
	if err != nil {
		return "", fmt.Errorf(
			"read version from %s via SSH: %w",
			server.Address,
			err,
		)
	}

	return version, nil
}

func parseCacheVersion(line string) (string, error) {
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")

	version, ok := strings.CutPrefix(line, "VERSION ")
	if !ok || version == "" || strings.ContainsAny(version, " \t\r\n") {
		return "", fmt.Errorf(
			"invalid version response %q; check the cache server protocol",
			line,
		)
	}

	return version, nil
}
