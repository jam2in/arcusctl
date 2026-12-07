package zk

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

type ensembleSummary struct {
	Name       string
	Servers    string
	DeployedAt string
}

type ensembleWarning struct {
	Name     string
	Messages []string
}

func summarizeEnsemble(
	meta *store.ZKMeta,
	servers []topology.ZKServer,
	members map[int]member,
	membershipErr error,
	probes []serverProbe,
) (ensembleSummary, []string) {
	summary := ensembleSummary{
		Name:       meta.Name,
		DeployedAt: meta.DeployedAt.Format("2006-01-02 15:04:05"),
	}

	if membershipErr != nil {
		summary.Servers = formatServers("unknown", len(servers))
		return summary, []string{membershipErr.Error()}
	}

	healthy := countHealthyServers(members, probes)
	summary.Servers = formatServers(strconv.Itoa(healthy), len(servers))
	warnings := append(
		missingMemberWarnings(servers, members),
		unexpectedMemberWarnings(servers, members)...,
	)
	slices.SortStableFunc(warnings, func(a, b serverWarning) int {
		return cmp.Compare(a.MyID, b.MyID)
	})
	return summary, serverMessages(warnings)
}

// FIXME: Same healthy check as checkEnsemble in status_check.go.
// Move it to healthy.go and use it from both.
func countHealthyServers(members map[int]member, probes []serverProbe) int {
	count := 0
	for _, probe := range probes {
		if _, inMembership := members[probe.MyID]; inMembership && probe.Err == nil {
			count++
		}
	}
	return count
}

func serverMessages(warnings []serverWarning) []string {
	var messages []string
	for _, warning := range warnings {
		for _, message := range warning.Messages {
			messages = append(messages, fmt.Sprintf(
				"myid=%d (%s): %s", warning.MyID, warning.Address, message,
			))
		}
	}
	return messages
}

func formatServers(healthy string, declared int) string {
	return healthy + "/" + strconv.Itoa(declared)
}
