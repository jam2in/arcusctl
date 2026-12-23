package zk

import (
	"bufio"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	membershipConfigPath = "/zookeeper/config"

	membershipReadAttempts = 30
	membershipReadInterval = time.Second
)

type membershipSnapshot struct {
	Members     map[int]member
	ServerLines []string
	Version     int64
}

type member struct {
	MyID         int
	Host         string
	QuorumPort   string
	ElectionPort string
	ClientHost   string
	ClientPort   string
}

func (m membershipSnapshot) clientAddresses() string {
	addresses := make([]string, 0, len(m.Members))

	for _, myID := range slices.Sorted(maps.Keys(m.Members)) {
		member := m.Members[myID]
		addresses = append(addresses, net.JoinHostPort(
			member.ClientHost,
			member.ClientPort,
		))
	}

	return strings.Join(addresses, ",")
}

func (m member) matchesServer(server topology.ZKServer) bool {
	host, clientPort, quorumPort, electionPort := server.ParseAddress()

	return m.MyID == server.MyID &&
		m.Host == host &&
		m.QuorumPort == quorumPort &&
		m.ElectionPort == electionPort &&
		m.ClientHost == host &&
		m.ClientPort == clientPort
}

func readMembershipConfig(conn *zk.Conn) (string, error) {
	data, _, err := conn.Get(membershipConfigPath)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func waitForMembership(servers []topology.ZKServer) (membershipSnapshot, error) {
	var err error
	for range membershipReadAttempts {
		var membership membershipSnapshot
		if membership, err = readMembership(servers); err == nil {
			return membership, nil
		}
		time.Sleep(membershipReadInterval)
	}

	return membershipSnapshot{}, err
}

func reconfigRemove(staying []topology.ZKServer, leaving []int, version int64) error {
	address := clientAddresses(staying)
	conn, err := internal.ConnectZooKeeper(address)
	if err != nil {
		return fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			address, err,
		)
	}
	defer conn.Close()

	leavingIDs := make([]string, 0, len(leaving))
	for _, myID := range leaving {
		leavingIDs = append(leavingIDs, strconv.Itoa(myID))
	}

	if _, err := conn.IncrementalReconfig(nil, leavingIDs, version); err != nil {
		return fmt.Errorf("reconfig to remove myid %v: %w", leaving, err)
	}

	return nil
}

func reconfigAdd(
	servers []topology.ZKServer,
	server topology.ZKServer,
	version int64,
) error {
	address := clientAddresses(servers)
	conn, err := internal.ConnectZooKeeper(address)
	if err != nil {
		return fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			address, err,
		)
	}
	defer conn.Close()

	joining := []string{serverConfigLine(server)}
	if _, err := conn.IncrementalReconfig(joining, nil, version); err != nil {
		return fmt.Errorf("reconfig to add myid=%d: %w", server.MyID, err)
	}

	return nil
}

func parseMember(myID int, value string) (member, error) {
	peer, client, ok := strings.Cut(strings.TrimSpace(value), ";")
	if !ok {
		return member{}, fmt.Errorf(
			"server.%d: missing client address in %q", myID, value,
		)
	}

	// The topology has no role, so drop the optional role suffix
	if i := strings.LastIndex(peer, ":"); i >= 0 {
		switch peer[i+1:] {
		case "participant", "observer":
			peer = peer[:i]
		}
	}

	// `host:quorumPort:electionPort` is the expected format for the peer string
	i := strings.LastIndex(peer, ":")
	if i < 0 {
		return member{}, fmt.Errorf(
			"server.%d: invalid peer address %q", myID, peer,
		)
	}
	electionPort := peer[i+1:]

	host, quorumPort, err := net.SplitHostPort(peer[:i])
	if err != nil {
		return member{}, fmt.Errorf(
			"server.%d: parse peer address %q: %w", myID, peer, err,
		)
	}
	if host == "" {
		return member{}, fmt.Errorf("server.%d: empty peer host", myID)
	}

	// If only a client port is specified, use the peer host
	clientHost := host
	clientPort := client
	if strings.Contains(client, ":") {
		clientHost, clientPort, err = net.SplitHostPort(client)
		if err != nil {
			return member{}, fmt.Errorf(
				"server.%d: parse client address %q: %w",
				myID, client, err,
			)
		}

		if clientHost == "" || clientHost == "0.0.0.0" || clientHost == "::" {
			clientHost = host
		}
	}

	for _, port := range []string{quorumPort, electionPort, clientPort} {
		if err := validateMemberPort(port); err != nil {
			return member{}, fmt.Errorf("server.%d: %w", myID, err)
		}
	}

	return member{
		MyID:         myID,
		Host:         host,
		QuorumPort:   quorumPort,
		ElectionPort: electionPort,
		ClientHost:   clientHost,
		ClientPort:   clientPort,
	}, nil
}

func validateMemberPort(value string) error {
	port, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("parse membership port %q: %w", value, err)
	}

	if port < 1 || port > 65535 {
		return fmt.Errorf("membership port %d is out of range (1-65535)", port)
	}
	return nil
}

func parseMembershipConfig(text string) (membershipSnapshot, error) {
	members := make(map[int]member)
	var serverLines []string
	var version int64
	versionFound := false

	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return membershipSnapshot{}, fmt.Errorf("invalid membership line: %q", line)
		}
		key = strings.TrimSpace(key)

		if key == "version" {
			// The config version is a hexadecimal zxid
			parsed, err := strconv.ParseInt(strings.TrimSpace(value), 16, 64)
			if err != nil {
				return membershipSnapshot{}, fmt.Errorf("parse version from %q: %w", line, err)
			}
			version = parsed
			versionFound = true
			continue
		}

		// Only parse lines that start with "server."
		if !strings.HasPrefix(key, "server.") {
			continue
		}

		idText := strings.TrimPrefix(key, "server.")
		myID, err := strconv.Atoi(idText)
		if err != nil {
			return membershipSnapshot{}, fmt.Errorf("parse myid from %q: %w", key, err)
		}
		if _, exists := members[myID]; exists {
			return membershipSnapshot{}, fmt.Errorf("duplicate myid %d in membership config", myID)
		}

		member, err := parseMember(myID, value)
		if err != nil {
			return membershipSnapshot{}, err
		}
		members[myID] = member
		serverLines = append(serverLines, line)
	}

	if err := scanner.Err(); err != nil {
		return membershipSnapshot{}, fmt.Errorf("scan membership config: %w", err)
	}

	if len(members) == 0 {
		return membershipSnapshot{}, fmt.Errorf("membership config contains no ZooKeeper servers")
	}

	if !versionFound {
		return membershipSnapshot{}, fmt.Errorf("membership config contains no version")
	}

	return membershipSnapshot{
		Members:     members,
		Version:     version,
		ServerLines: serverLines,
	}, nil
}

func readMembership(servers []topology.ZKServer) (membershipSnapshot, error) {
	if len(servers) == 0 {
		return membershipSnapshot{}, fmt.Errorf("no ZooKeeper servers in topology")
	}

	address := clientAddresses(servers)
	conn, err := internal.ConnectZooKeeper(address)
	if err != nil {
		return membershipSnapshot{}, fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			address, err,
		)
	}
	defer conn.Close()

	membership, err := readMembershipWith(conn)
	if err != nil {
		return membershipSnapshot{}, fmt.Errorf(
			"read membership from ZooKeeper %s: %w", address, err,
		)
	}
	return membership, nil
}

// readMembershipWith reads the membership after syncing with the leader so that
// a lagging follower cannot return a stale configuration.
func readMembershipWith(conn *zk.Conn) (membershipSnapshot, error) {
	if _, err := conn.Sync(membershipConfigPath); err != nil {
		return membershipSnapshot{}, fmt.Errorf(
			"sync %s; check ensemble connectivity and quorum: %w",
			membershipConfigPath, err,
		)
	}

	text, err := readMembershipConfig(conn)
	if err != nil {
		return membershipSnapshot{}, fmt.Errorf(
			"read %s; check ensemble connectivity and quorum: %w",
			membershipConfigPath, err,
		)
	}

	membership, err := parseMembershipConfig(text)
	if err != nil {
		return membershipSnapshot{}, fmt.Errorf("parse membership: %w", err)
	}
	return membership, nil
}

func ReadClientAddresses(conn *zk.Conn) (string, error) {
	membership, err := readMembershipWith(conn)
	if err != nil {
		return "", err
	}

	return membership.clientAddresses(), nil
}

// clientAddresses joins the client addresses of the servers into a connection string.
func clientAddresses(servers []topology.ZKServer) string {
	addresses := make([]string, 0, len(servers))
	for _, server := range servers {
		host, clientPort, _, _ := server.ParseAddress()
		addresses = append(addresses, net.JoinHostPort(host, clientPort))
	}
	return strings.Join(addresses, ",")
}
