package cluster

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
)

type cacheNode struct {
	IPAddress       string
	HostnameAddress string
	Group           string
	Role            string
}

type cacheList struct {
	Nodes        map[string]cacheNode
	Unregistered bool
}

func (l *cacheList) add(node cacheNode) {
	if l.Nodes == nil {
		l.Nodes = make(map[string]cacheNode)
	}
	l.Nodes[node.IPAddress] = node
	// A cache node finds its cache_server_mapping by the same
	// <hostname>:<port>, so this matches a host name topology address.
	if node.HostnameAddress == "" {
		return
	}
	if _, taken := l.Nodes[node.HostnameAddress]; !taken {
		l.Nodes[node.HostnameAddress] = node
	}
}

func (l cacheList) uniqueNodes() []cacheNode {
	nodes := make([]cacheNode, 0, len(l.Nodes))
	for key, node := range l.Nodes {
		if key == node.IPAddress {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func clusterExistsInZK(
	zkAddress string,
	serviceCode string,
	edition topology.ClusterEdition,
) (bool, error) {
	conn, err := internal.ConnectZooKeeper(zkAddress)
	if err != nil {
		return false, fmt.Errorf("connect to ZooKeeper: %w", err)
	}
	defer conn.Close()

	return clusterExistsInZKWith(conn, serviceCode, edition)
}

func clusterExistsInZKWith(
	conn *zk.Conn,
	serviceCode string,
	edition topology.ClusterEdition,
) (bool, error) {
	serviceCodePath := path.Join(
		rootForEdition(edition),
		internal.ZPATH_CACHE_LIST,
		serviceCode,
	)

	exists, _, err := conn.Exists(serviceCodePath)
	if err != nil {
		return false, fmt.Errorf("check service code %q in ZooKeeper: %w", serviceCode, err)
	}

	return exists, nil
}

func rootForEdition(edition topology.ClusterEdition) string {
	switch edition {
	case topology.CommunityEdition:
		return internal.ZPATH_ROOT

	case topology.EnterpriseEdition:
		return internal.ZPATH_REPL_ROOT

	default:
		panic(fmt.Sprintf("unsupported cluster edition: %q", edition))
	}
}

func registerZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	root := rootForEdition(edition)

	// service code based path for cache_list and client_list
	for _, base := range []string{internal.ZPATH_CACHE_LIST, internal.ZPATH_CLIENT_LIST} {
		zpath := path.Join(root, base, topo.ServiceCode)
		if err := internal.EnsureZNode(conn, zpath); err != nil {
			return fmt.Errorf("create znode %s: %w", zpath, err)
		}
	}

	// cache server mapping path
	for _, server := range topo.Servers {
		zpath := mappingPath(topo, server, edition)
		if err := internal.EnsureZNode(conn, zpath); err != nil {
			return fmt.Errorf("create znode %s: %w", zpath, err)
		}
	}

	// enterprise: group list path
	if edition == topology.EnterpriseEdition {
		for _, server := range topo.Servers {
			zpath := groupListPath(topo, edition, server.Group.Name)
			if err := internal.EnsureZNode(conn, zpath); err != nil {
				return fmt.Errorf("create znode %s: %w", zpath, err)
			}
		}
	}

	return nil
}

func unregisterZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	root := rootForEdition(edition)

	// cache_server_mapping
	for _, server := range topo.Servers {
		zpath := path.Join(root, internal.ZPATH_CACHE_SERVER_MAPPING, server.Address)
		if err := internal.DeleteZNode(conn, zpath); err != nil {
			return fmt.Errorf("delete znode %s: %w", zpath, err)
		}
	}

	// cache_list, client_list
	for _, base := range []string{internal.ZPATH_CACHE_LIST, internal.ZPATH_CLIENT_LIST} {
		zpath := path.Join(root, base, topo.ServiceCode)
		if err := internal.DeleteZNode(conn, zpath); err != nil {
			return fmt.Errorf("delete znode %s: %w", zpath, err)
		}
	}

	// enterprise: group_list
	if edition == topology.EnterpriseEdition {
		for _, server := range topo.Servers {
			zpath := path.Join(root, internal.ZPATH_GROUP_LIST, topo.ServiceCode, server.Group.Name)
			if err := internal.DeleteZNode(conn, zpath); err != nil {
				return fmt.Errorf("delete znode %s: %w", zpath, err)
			}
		}
	}

	return nil
}

func mappingPath(
	topo *topology.ClusterTopology,
	server topology.CacheServer,
	edition topology.ClusterEdition,
) string {
	return path.Join(
		rootForEdition(edition),
		internal.ZPATH_CACHE_SERVER_MAPPING,
		server.Address,
		mappingNodeName(topo, server, edition))
}

func groupListPath(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	groupName string,
) string {
	return path.Join(
		rootForEdition(edition),
		internal.ZPATH_GROUP_LIST,
		topo.ServiceCode,
		groupName)
}

func mappingNodeName(
	topo *topology.ClusterTopology,
	server topology.CacheServer,
	edition topology.ClusterEdition,
) string {
	if edition == topology.CommunityEdition {
		return topo.ServiceCode
	}
	return fmt.Sprintf("%s^%s^%s:%d",
		topo.ServiceCode, server.Group.Name, server.Host(), server.Group.Port)
}

func readCacheList(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
) (cacheList, error) {

	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return cacheList{}, fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			topo.ZooKeeper,
			err,
		)
	}
	defer conn.Close()

	return readCacheListWith(conn, topo, edition)
}

func readCacheListWith(
	conn *zk.Conn,
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
) (cacheList, error) {
	list, err := readCacheNodes(conn, topo.ServiceCode, edition)
	if err != nil {
		return cacheList{}, fmt.Errorf(
			"read cache_list for %q from ZooKeeper %s; "+
				"check connectivity, permissions and registration: %w",
			topo.ServiceCode,
			topo.ZooKeeper,
			err,
		)
	}

	return list, nil
}

func readCacheNodes(
	conn *zk.Conn,
	serviceCode string,
	edition topology.ClusterEdition,
) (cacheList, error) {
	result := cacheList{
		Nodes: make(map[string]cacheNode),
	}

	root := rootForEdition(edition)
	zpath := path.Join(
		root,
		internal.ZPATH_CACHE_LIST,
		serviceCode,
	)

	children, _, err := conn.Children(zpath)
	if errors.Is(err, zk.ErrNoNode) {
		result.Unregistered = true
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("read children of %s: %w", zpath, err)
	}

	for _, child := range children {
		node, err := parseCacheNode(child, edition)
		if err != nil {
			return result, err
		}

		result.add(node)
	}

	return result, nil
}

func parseCacheNode(
	name string,
	edition topology.ClusterEdition,
) (cacheNode, error) {
	node := cacheNode{}
	address := name

	if edition == topology.EnterpriseEdition {
		parts := strings.Split(name, "^")
		if len(parts) != 3 || parts[0] == "" {
			return node, fmt.Errorf(
				"invalid cache_list node %q; check its naming format",
				name,
			)
		}

		node.Group = parts[0]

		switch parts[1] {
		case "M":
			node.Role = "master"
		case "S":
			node.Role = "slave"
		default:
			return node, fmt.Errorf(
				"invalid role in cache_list node %q; expected M or S",
				name,
			)
		}

		address = parts[2]
	}

	colon := strings.LastIndex(address, ":")
	if colon < 0 {
		return node, fmt.Errorf(
			"invalid address in cache_list node %q; expected host:port",
			name,
		)
	}

	// The name ends with "<ip>:<port>-<hostname>"; the hostname may contain "-".
	port, hostname, _ := strings.Cut(address[colon+1:], "-")
	node.IPAddress = address[:colon+1] + port
	if hostname != "" {
		node.HostnameAddress = net.JoinHostPort(hostname, port)
	}

	return node, nil
}

func readRegisteredServices(
	conn *zk.Conn,
	zkAddress string,
) ([]registeredService, error) {
	var services []registeredService

	editions := []topology.ClusterEdition{
		topology.CommunityEdition,
		topology.EnterpriseEdition,
	}

	for _, edition := range editions {
		base := path.Join(rootForEdition(edition), internal.ZPATH_CACHE_LIST)

		serviceCodes, _, err := conn.Children(base)
		if errors.Is(err, zk.ErrNoNode) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf(
				"read children of %s from ZooKeeper %s: %w",
				base, zkAddress, err,
			)
		}
		sort.Strings(serviceCodes)

		for _, serviceCode := range serviceCodes {
			zpath := path.Join(base, serviceCode)

			nodes, _, err := conn.Children(zpath)
			if errors.Is(err, zk.ErrNoNode) {
				continue
			}
			if err != nil {
				return nil, fmt.Errorf(
					"read children of %s from ZooKeeper %s: %w",
					zpath, zkAddress, err,
				)
			}

			services = append(services, registeredService{
				ServiceCode: serviceCode,
				Edition:     edition,
				Joined:      len(nodes),
			})
		}
	}

	return services, nil
}

// zkConnections shares one ZooKeeper connection per ensemble,
// so clusters that use the same ensemble are read over a single session.
type zkConnections struct {
	conns map[string]*zk.Conn
}

func newZKConnections() *zkConnections {
	return &zkConnections{conns: make(map[string]*zk.Conn)}
}

func (c *zkConnections) get(zkAddress string) (*zk.Conn, error) {
	ensemble := normalizeZooKeeperAddress(zkAddress)
	if conn, ok := c.conns[ensemble]; ok {
		return conn, nil
	}

	conn, err := internal.ConnectZooKeeper(ensemble)
	if err != nil {
		return nil, fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			ensemble, err,
		)
	}

	c.conns[ensemble] = conn
	return conn, nil
}

func (c *zkConnections) ensembles() []string {
	return slices.Sorted(maps.Keys(c.conns))
}

func (c *zkConnections) closeAll() {
	for _, conn := range c.conns {
		conn.Close()
	}
}

func normalizeZooKeeperAddress(zkAddress string) string {
	servers := strings.Split(zkAddress, ",")
	for i, server := range servers {
		servers[i] = strings.TrimSpace(server)
	}
	sort.Strings(servers)

	return strings.Join(servers, ",")
}

func registerJoiningZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	target scaleTarget,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	for _, zpath := range joiningZNodes(topo, edition, target) {
		if err := internal.EnsureZNode(conn, zpath); err != nil {
			return fmt.Errorf("create znode %s: %w", zpath, err)
		}
	}

	return nil
}

// joiningZNodes lists the ZNodes scale-out registers for the target alone;
// cache_list and client_list of the service code are shared with existing nodes.
func joiningZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	target scaleTarget,
) []string {
	var zpaths []string
	for _, server := range target.Servers {
		zpaths = append(zpaths, mappingPath(topo, server, edition))
	}
	if edition == topology.EnterpriseEdition {
		zpaths = append(zpaths, groupListPath(topo, edition, target.Name))
	}
	return zpaths
}

// unregisterRemovedZNodes deletes only the targets' own mappings, unlike
// unregisterZNodes, which deletes whole address nodes when the cluster is
// deleted: another service code may map the same address.
func unregisterRemovedZNodes(
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	plan scaleInPlan,
) error {
	conn, err := internal.ConnectZooKeeper(topo.ZooKeeper)
	if err != nil {
		return err
	}
	defer conn.Close()

	for _, target := range plan.Targets {
		// cache_server_mapping
		for _, server := range target.Servers {
			zpath := mappingPath(topo, server, edition)
			if err := deleteZNodeIfExists(conn, zpath); err != nil {
				return err
			}
			err := deleteZNodeIfExists(conn, path.Dir(zpath))
			if err != nil && !errors.Is(err, zk.ErrNotEmpty) {
				return err
			}
		}

		// enterprise: group_list
		if edition == topology.EnterpriseEdition {
			if err := deleteZNodeIfExists(conn, groupListPath(topo, edition, target.Name)); err != nil {
				return err
			}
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
