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
		nodeAddresses, _ := cmd.Flags().GetStringSlice("node")
		groupNames, _ := cmd.Flags().GetStringSlice("group")
		purge, _ := cmd.Flags().GetBool("purge")
		return cluster.ScaleIn(args[0], nodeAddresses, groupNames, purge)
	},
}

func init() {
	scaleInCmd.Flags().StringSlice("node", nil, "comma-separated node addresses to remove (community edition only)")
	scaleInCmd.Flags().StringSlice("group", nil, "comma-separated replication groups to remove (enterprise edition only)")
	scaleInCmd.Flags().Bool("purge", false, "also remove installation directories no remaining cache node uses")
	scaleInCmd.MarkFlagsOneRequired("node", "group")
	scaleInCmd.MarkFlagsMutuallyExclusive("node", "group")
}
