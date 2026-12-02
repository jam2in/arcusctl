package zk

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	mntrDialTimeout = 2 * time.Second
	mntrReadTimeout = 3 * time.Second
)

var errMntrNotWhitelisted = errors.New(
	`mntr is not whitelisted; add "mntr" to 4lw.commands.whitelist in zoo.cfg and restart the ZooKeeper server`,
)

var errMntrNotServing = errors.New(
	`ZooKeeper server is not currently serving requests`,
)

type mntrResult struct {
	Version     string
	Mode        string
	Connections int
}

type serverProbe struct {
	MyID    int
	Address string
	Mntr    mntrResult
	Err     error
}

func probeServers(servers []topology.ZKServer) []serverProbe {
	probes := make([]serverProbe, 0, len(servers))
	for _, server := range servers {
		host, clientPort, _, _ := server.ParseAddress()
		probes = append(probes, serverProbe{
			MyID:    server.MyID,
			Address: net.JoinHostPort(host, clientPort),
		})
	}
	slices.SortFunc(probes, func(a, b serverProbe) int {
		return cmp.Compare(a.MyID, b.MyID)
	})

	var wg sync.WaitGroup
	for i := range probes {
		wg.Go(func() {
			probes[i].Mntr, probes[i].Err = requestMntr(probes[i].Address)
		})
	}
	wg.Wait()

	return probes
}

func requestMntr(addr string) (mntrResult, error) {
	conn, err := net.DialTimeout("tcp", addr, mntrDialTimeout)
	if err != nil {
		return mntrResult{}, err
	}
	defer conn.Close()

	if err := conn.SetDeadline(time.Now().Add(mntrReadTimeout)); err != nil {
		return mntrResult{}, fmt.Errorf("set deadline for %s: %w", addr, err)
	}

	if _, err := conn.Write([]byte("mntr")); err != nil {
		return mntrResult{}, fmt.Errorf("send mntr command to %s: %w", addr, err)
	}

	body, err := io.ReadAll(conn)
	if err != nil {
		return mntrResult{}, fmt.Errorf("read mntr response from %s: %w", addr, err)
	}

	return parseMntr(string(body))
}

func parseMntr(text string) (mntrResult, error) {
	if strings.Contains(text, "not executed") {
		return mntrResult{}, errMntrNotWhitelisted
	}

	if strings.Contains(text, "not currently serving requests") {
		return mntrResult{}, errMntrNotServing
	}

	var mntr mntrResult

	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		key, value, ok := strings.Cut(scanner.Text(), "\t")
		if !ok {
			continue
		}

		switch key {
		case "zk_version":
			mntr.Version = shortVersion(value)
		case "zk_server_state":
			mntr.Mode = strings.TrimSpace(value)
		case "zk_num_alive_connections":
			count, err := parseCount(key, value)
			if err != nil {
				return mntrResult{}, err
			}
			mntr.Connections = count
		}
	}

	if err := scanner.Err(); err != nil {
		return mntrResult{}, fmt.Errorf("scan mntr response: %w", err)
	}

	if mntr.Version == "" || mntr.Mode == "" {
		return mntrResult{}, errors.New("mntr response is missing zk_version or zk_server_state")
	}

	return mntr, nil
}

func shortVersion(value string) string {
	if i := strings.IndexAny(value, "-,"); i >= 0 {
		return strings.TrimSpace(value[:i])
	}
	return strings.TrimSpace(value)
}

func parseCount(key string, value string) (int, error) {
	count, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s from mntr response: %w", key, err)
	}
	return count, nil
}
