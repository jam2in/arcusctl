package cluster

import (
	"github.com/jam2in/arcusctl/internal/cluster"
	"github.com/spf13/cobra"
)

var scaleInCmd = &cobra.Command{
	Use:   "scale-in <servicecode> (--node <address>[,...] | --group <group-name>[,...]) [--purge]",
	Short: "Remove cache nodes or replication groups from an Arcus cluster",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		nodeAddresses, err := cmd.Flags().GetStringSlice("node")
		if err != nil {
			return err
		}
		groupNames, err := cmd.Flags().GetStringSlice("group")
		if err != nil {
			return err
		}
		purge, err := cmd.Flags().GetBool("purge")
		if err != nil {
			return err
		}
		return cluster.ScaleIn(args[0], nodeAddresses, groupNames, purge)
	},
}

func init() {
	flags := scaleInCmd.Flags()
	flags.StringSlice(
		"node", nil,
		"comma-separated cache node addresses to remove (community edition only)",
	)
	flags.StringSlice(
		"group", nil,
		"comma-separated replication groups to remove (enterprise edition only)",
	)
	flags.Bool(
		"purge", false,
		"also remove installation directories no remaining cache node uses",
	)
	scaleInCmd.MarkFlagsOneRequired("node", "group")
	scaleInCmd.MarkFlagsMutuallyExclusive("node", "group")
}
