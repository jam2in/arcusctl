package zk

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/go-zookeeper/zk"
	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
)

const membershipConfigPath = "/zookeeper/config"

type member struct {
	MyID         int
	Host         string
	QuorumPort   string
	ElectionPort string
	ClientHost   string
	ClientPort   string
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

func parseMembershipConfig(text string) (map[int]member, error) {
	members := make(map[int]member)

	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("invalid membership line: %q", line)
		}
		key = strings.TrimSpace(key)

		// Only parse lines that start with "server."
		if !strings.HasPrefix(key, "server.") {
			continue
		}

		idText := strings.TrimPrefix(key, "server.")
		myID, err := strconv.Atoi(idText)
		if err != nil {
			return nil, fmt.Errorf("parse myid from %q: %w", key, err)
		}
		if _, exists := members[myID]; exists {
			return nil, fmt.Errorf("duplicate myid %d in membership config", myID)
		}

		member, err := parseMember(myID, value)
		if err != nil {
			return nil, err
		}
		members[myID] = member
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan membership config: %w", err)
	}

	if len(members) == 0 {
		return nil, fmt.Errorf("membership config contains no ZooKeeper servers")
	}

	return members, nil
}

func readMembership(servers []topology.ZKServer) (map[int]member, error) {
	if len(servers) == 0 {
		return nil, fmt.Errorf("no ZooKeeper servers in topology")
	}

	addresses := make([]string, 0, len(servers))
	for _, server := range servers {
		host, clientPort, _, _ := server.ParseAddress()
		addresses = append(addresses, net.JoinHostPort(host, clientPort))
	}

	address := strings.Join(addresses, ",")
	conn, err := internal.ConnectZooKeeper(address)
	if err != nil {
		return nil, fmt.Errorf(
			"connect to ZooKeeper %s; check ensemble connectivity: %w",
			address, err,
		)
	}
	defer conn.Close()

	text, err := readMembershipConfig(conn)
	if err != nil {
		return nil, fmt.Errorf(
			"read %s from ZooKeeper %s; check ensemble connectivity and quorum: %w",
			membershipConfigPath, address, err,
		)
	}

	members, err := parseMembershipConfig(text)
	if err != nil {
		return nil, fmt.Errorf("parse membership from %s: %w", address, err)
	}
	return members, nil
}
