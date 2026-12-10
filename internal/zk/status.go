package zk

import (
	"errors"
	"fmt"
	"io"
	"os"
	"text/tabwriter"
)

func Status(ensembleName string) error {
	_, topo, err := loadEnsemble(ensembleName)
	if err != nil {
		return err
	}

	membership, membershipErr := readMembership(topo.Servers)
	probes := probeServers(topo.Servers)

	ensembleStatus := checkEnsemble(
		topo.Servers,
		membership.Members,
		membershipErr,
		probes,
	)

	return errors.Join(
		membershipErr,
		printEnsembleStatus(os.Stdout, topo.Name, ensembleStatus),
	)
}

func printEnsembleStatus(
	out io.Writer,
	ensembleName string,
	status ensembleStatus,
) error {
	fmt.Fprintf(out, "ZooKeeper ensemble %q\n", ensembleName)
	if status.MembershipFound {
		fmt.Fprintf(out, "Servers: %d/%d healthy\n\n", status.Healthy, len(status.Servers))
	} else {
		fmt.Fprintf(out, "Servers: unknown/%d healthy\n\n", len(status.Servers))
	}

	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "MYID\tADDRESS\tVERSION\tMODE\tCONNECTIONS")
	for _, server := range status.Servers {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n",
			server.MyID,
			server.Address,
			server.Version,
			server.Mode,
			server.Connections,
		)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("print ZooKeeper status table: %w", err)
	}

	if len(status.Warnings) > 0 {
		fmt.Fprintln(out, "\nWarnings:")
		for _, warning := range status.Warnings {
			fmt.Fprintf(out, "  myid=%d (%s):\n", warning.MyID, warning.Address)
			for _, message := range warning.Messages {
				fmt.Fprintf(out, "    - %s\n", message)
			}
		}
	}

	return nil
}
