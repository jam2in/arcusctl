package cluster

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal/store"
)

func List() error {
	serviceCodes, err := store.ListCluster()
	if err != nil {
		return fmt.Errorf("list Arcus clusters: %w", err)
	}

	if len(serviceCodes) == 0 {
		fmt.Println("No Arcus cluster deployed on this machine.")
		return nil
	}

	conns := newZKConnections()
	defer conns.closeAll()

	summaries, serviceWarnings := summarizeDeployedClusters(serviceCodes, conns)

	notDeployed, ensembleWarnings := checkNotDeployedServices(serviceCodes, conns)
	serviceWarnings = append(serviceWarnings, notDeployed...)

	return printClusterList(os.Stdout, summaries, ensembleWarnings, serviceWarnings)
}

func summarizeDeployedClusters(
	serviceCodes []string,
	conns *zkConnections,
) ([]clusterSummary, []serviceWarning) {
	var summaries []clusterSummary
	var warnings []serviceWarning

	for _, serviceCode := range serviceCodes {
		summary, messages := getClusterSummary(serviceCode, conns)

		summaries = append(summaries, summary)
		if len(messages) > 0 {
			warnings = append(warnings, serviceWarning{
				ServiceCode: serviceCode,
				Messages:    messages,
			})
		}
	}

	return summaries, warnings
}

func getClusterSummary(
	serviceCode string,
	conns *zkConnections,
) (clusterSummary, []string) {
	meta, topo, edition, err := loadCluster(serviceCode)
	if err != nil {
		message := fmt.Sprintf("cannot load deployment record: %v", err)
		return noMetadataClusterSummary(serviceCode), []string{message}
	}

	conn, err := conns.get(topo.ZooKeeper)
	if err != nil {
		return summarizeCluster(meta, topo, edition, cacheList{}, err)
	}

	list, cacheListErr := readCacheListWith(conn, topo, edition)
	return summarizeCluster(meta, topo, edition, list, cacheListErr)
}

func noMetadataClusterSummary(serviceCode string) clusterSummary {
	return clusterSummary{
		ServiceCode: serviceCode,
		Edition:     "<error>",
		Nodes:       "-",
		Groups:      "-",
		DeployedAt:  "-",
	}
}

func checkNotDeployedServices(
	serviceCodes []string,
	conns *zkConnections,
) ([]serviceWarning, []string) {
	deployed := make(map[string]bool, len(serviceCodes))
	for _, serviceCode := range serviceCodes {
		deployed[serviceCode] = true
	}

	var serviceWarnings []serviceWarning
	var ensembleWarnings []string
	for _, ensemble := range conns.ensembles() {
		registered, err := readRegisteredServices(conns.conns[ensemble], ensemble)
		if err != nil {
			ensembleWarnings = append(ensembleWarnings, fmt.Sprintf(
				"cannot check service codes not deployed by arcusctl: %v", err,
			))
			continue
		}
		serviceWarnings = append(serviceWarnings, notDeployedServiceWarnings(ensemble, registered, deployed)...)
	}

	return serviceWarnings, ensembleWarnings
}

func printClusterList(
	out io.Writer,
	summaries []clusterSummary,
	ensembleWarnings []string,
	serviceWarnings []serviceWarning,
) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "SERVICECODE\tEDITION\tNODES\tGROUPS\tDEPLOYED_AT")

	for _, summary := range summaries {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			summary.ServiceCode,
			summary.Edition,
			summary.Nodes,
			summary.Groups,
			summary.DeployedAt,
		)
	}

	if err := w.Flush(); err != nil {
		return err
	}

	if len(ensembleWarnings) == 0 && len(serviceWarnings) == 0 {
		return nil
	}

	fmt.Fprintln(out, "\nWarnings:")

	for _, warning := range ensembleWarnings {
		fmt.Fprintf(out, "  - %s\n", warning)
	}

	for _, warning := range serviceWarnings {
		fmt.Fprintf(out, "  %s:\n", warning.ServiceCode)
		for _, message := range warning.Messages {
			fmt.Fprintf(out, "    - %s\n", message)
		}
	}

	return nil
}
