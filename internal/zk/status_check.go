package zk

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"

	"github.com/jam2in/arcusctl/internal/topology"
)

type serverStatus struct {
	MyID        int
	Address     string
	Version     string
	Mode        string
	Connections string
}

type serverWarning struct {
	MyID     int
	Address  string
	Messages []string
}

type ensembleStatus struct {
	Servers         []serverStatus
	Warnings        []serverWarning
	Healthy         int
	MembershipFound bool
}

func checkEnsemble(
	servers []topology.ZKServer,
	members map[int]member,
	membershipErr error,
	probes []serverProbe,
) ensembleStatus {
	status := ensembleStatus{MembershipFound: membershipErr == nil}
	var warnings []serverWarning

	for _, probe := range probes {
		status.Servers = append(status.Servers, buildServerStatus(probe))

		_, inMembership := members[probe.MyID]
		if probe.Err == nil && status.MembershipFound && inMembership {
			status.Healthy++
		}

		if probe.Err != nil {
			warnings = append(warnings, serverWarning{
				MyID:    probe.MyID,
				Address: probe.Address,
				Messages: []string{fmt.Sprintf(
					"not responding (%s)", rootCause(probe.Err),
				)},
			})
		}
	}

	if status.MembershipFound {
		warnings = append(warnings, missingMemberWarnings(servers, members)...)
		warnings = append(warnings, unexpectedMemberWarnings(servers, members)...)
	}
	status.Warnings = groupByServer(warnings)

	return status
}

func buildServerStatus(probe serverProbe) serverStatus {
	server := serverStatus{
		MyID:        probe.MyID,
		Address:     probe.Address,
		Version:     "-",
		Mode:        "-",
		Connections: "-",
	}

	if probe.Err == nil {
		server.Version = probe.Mntr.Version
		server.Mode = probe.Mntr.Mode
		server.Connections = strconv.Itoa(probe.Mntr.Connections)
	}

	return server
}

func missingMemberWarnings(
	servers []topology.ZKServer,
	members map[int]member,
) []serverWarning {
	var warnings []serverWarning
	for _, server := range servers {
		if _, inMembership := members[server.MyID]; inMembership {
			continue
		}

		host, clientPort, _, _ := server.ParseAddress()
		warnings = append(warnings, serverWarning{
			MyID:     server.MyID,
			Address:  net.JoinHostPort(host, clientPort),
			Messages: []string{"not in ensemble membership"},
		})
	}
	return warnings
}

func unexpectedMemberWarnings(
	servers []topology.ZKServer,
	members map[int]member,
) []serverWarning {
	declared := make(map[int]topology.ZKServer, len(servers))
	for _, server := range servers {
		declared[server.MyID] = server
	}

	var warnings []serverWarning
	for myID, member := range members {
		server, isDeclared := declared[myID]

		switch {
		case !isDeclared:
			warnings = append(warnings, serverWarning{
				MyID:     myID,
				Address:  net.JoinHostPort(member.ClientHost, member.ClientPort),
				Messages: []string{"in ensemble membership but not in the stored topology"},
			})
		case !member.matchesServer(server):
			warnings = append(warnings, serverWarning{
				MyID:    myID,
				Address: net.JoinHostPort(member.ClientHost, member.ClientPort),
				Messages: []string{fmt.Sprintf(
					"address differs (topology=%s, actual=%s)",
					server.Address, memberAddress(member),
				)},
			})
		}
	}

	slices.SortFunc(warnings, func(a, b serverWarning) int {
		return cmp.Compare(a.MyID, b.MyID)
	})
	return warnings
}

// The topology form has no room for a client host that differs from the
// peer host, so such a client address is appended.
func memberAddress(m member) string {
	address := fmt.Sprintf(
		"%s:%s:%s:%s",
		m.Host,
		m.ClientPort,
		m.QuorumPort,
		m.ElectionPort,
	)
	if m.ClientHost != m.Host {
		address += fmt.Sprintf(
			" (client=%s)",
			net.JoinHostPort(m.ClientHost, m.ClientPort),
		)
	}
	return address
}

func groupByServer(warnings []serverWarning) []serverWarning {
	slices.SortStableFunc(warnings, func(a, b serverWarning) int {
		return cmp.Compare(a.MyID, b.MyID)
	})

	var grouped []serverWarning
	for _, warning := range warnings {
		last := len(grouped) - 1
		if last >= 0 && grouped[last].MyID == warning.MyID {
			grouped[last].Messages = append(grouped[last].Messages, warning.Messages...)
			continue
		}
		grouped = append(grouped, warning)
	}
	return grouped
}

// FIXME: Same as rootCause in internal/cluster/status_check.go.
// Merge the two into the internal package.
func rootCause(err error) string {
	for {
		cause := errors.Unwrap(err)
		if cause == nil {
			return err.Error()
		}
		err = cause
	}
}
