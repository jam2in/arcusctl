package cluster

import (
	"fmt"
	"strconv"

	"github.com/jam2in/arcusctl/internal/store"
	"github.com/jam2in/arcusctl/internal/topology"
)

// clusterSummary is one row of `cluster list`.
// Nodes and Groups are shown as "<joined>/<declared>": the numerator
// comes from cache_list and the denominator from the stored topology.
type clusterSummary struct {
	ServiceCode string
	Edition     string
	Nodes       string
	Groups      string
	DeployedAt  string
}

type serviceWarning struct {
	ServiceCode string
	Messages    []string
}

type registeredService struct {
	ServiceCode string
	Edition     topology.ClusterEdition
	Joined      int
}

func summarizeCluster(
	meta *store.ClusterMeta,
	topo *topology.ClusterTopology,
	edition topology.ClusterEdition,
	list cacheList,
	cacheListErr error,
) (clusterSummary, []string) {
	summary := clusterSummary{
		ServiceCode: meta.ServiceCode,
		Edition:     string(edition),
		DeployedAt:  meta.DeployedAt.Format("2006-01-02 15:04:05"),
	}

	var messages []string
	joinedNodes, joinedGroups := "unknown", "unknown"

	switch {
	case cacheListErr != nil:
		messages = []string{cacheListErr.Error()}

	case list.Unregistered:
		joinedNodes, joinedGroups = "0", "0"
		messages = []string{"not registered in cache_list"}

	default:
		nodes, groups := countJoined(topo, list)
		joinedNodes, joinedGroups = strconv.Itoa(nodes), strconv.Itoa(groups)
		messages = unexpectedNodeMessages(topo, list)
	}

	summary.Nodes = formatJoined(joinedNodes, len(topo.Servers))
	summary.Groups = "-"
	if edition == topology.EnterpriseEdition {
		summary.Groups = formatJoined(joinedGroups, topo.GroupCount())
	}

	return summary, messages
}

func countJoined(
	topo *topology.ClusterTopology,
	list cacheList,
) (nodes, groups int) {
	seen := make(map[string]bool)

	for _, server := range topo.Servers {
		node, ok := list.Nodes[server.Address]
		if !ok {
			continue
		}

		nodes++
		if node.Group != "" {
			seen[node.Group] = true
		}
	}

	return nodes, len(seen)
}

func unexpectedNodeMessages(
	topo *topology.ClusterTopology,
	list cacheList,
) []string {
	var messages []string
	for _, warning := range unexpectedNodeWarnings(topo, list) {
		for _, message := range warning.Messages {
			messages = append(messages, fmt.Sprintf("%s: %s", warning.Address, message))
		}
	}

	return messages
}

func formatJoined(joined string, declared int) string {
	return joined + "/" + strconv.Itoa(declared)
}

func notDeployedServiceWarnings(
	zkAddress string,
	registered []registeredService,
	deployed map[string]bool,
) []serviceWarning {
	var warnings []serviceWarning

	for _, service := range registered {
		if deployed[service.ServiceCode] {
			continue
		}

		warnings = append(warnings, serviceWarning{
			ServiceCode: service.ServiceCode,
			Messages: []string{fmt.Sprintf(
				"registered in ZooKeeper %s (edition: %s, joined: %d) "+
					"but not deployed by arcusctl on this machine",
				zkAddress, service.Edition, service.Joined,
			)},
		})
	}

	return warnings
}
