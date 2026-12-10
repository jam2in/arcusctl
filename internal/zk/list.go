package zk

import (
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal/store"
)

func List() error {
	names, err := store.ListZK()
	if err != nil {
		return fmt.Errorf("list ZooKeeper ensembles: %w", err)
	}

	if len(names) == 0 {
		fmt.Println("No ZooKeeper ensemble deployed on this machine.")
		return nil
	}

	var summaries []ensembleSummary
	var warnings []ensembleWarning
	for _, name := range names {
		summary, messages := getEnsembleSummary(name)

		summaries = append(summaries, summary)
		if len(messages) > 0 {
			warnings = append(warnings, ensembleWarning{
				Name:     name,
				Messages: messages,
			})
		}
	}

	return printEnsembleList(os.Stdout, summaries, warnings)
}

func getEnsembleSummary(name string) (ensembleSummary, []string) {
	meta, topo, err := loadEnsemble(name)
	if err != nil {
		message := fmt.Sprintf("cannot load deployment record: %v", err)
		return noMetadataEnsembleSummary(name), []string{message}
	}

	membership, membershipErr := readMembership(topo.Servers)

	var probes []serverProbe
	if membershipErr == nil {
		probes = probeServers(topo.Servers)
	}
	return summarizeEnsemble(meta, topo.Servers, membership.Members, membershipErr, probes)
}

func noMetadataEnsembleSummary(name string) ensembleSummary {
	return ensembleSummary{
		Name:       name,
		Servers:    "-",
		DeployedAt: "-",
	}
}

func printEnsembleList(
	out io.Writer,
	summaries []ensembleSummary,
	warnings []ensembleWarning,
) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tSERVERS\tDEPLOYED_AT")
	for _, summary := range summaries {
		fmt.Fprintf(w, "%s\t%s\t%s\n",
			summary.Name,
			summary.Servers,
			summary.DeployedAt,
		)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("print ZooKeeper list table: %w", err)
	}

	if len(warnings) == 0 {
		return nil
	}

	fmt.Fprintln(out, "\nWarnings:")
	for _, warning := range warnings {
		fmt.Fprintf(out, "  %s:\n", warning.Name)
		for _, message := range warning.Messages {
			fmt.Fprintf(out, "    - %s\n", message)
		}
	}

	return nil
}
