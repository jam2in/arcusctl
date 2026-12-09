package cluster

import (
	"github.com/jam2in/arcusctl/internal/cluster"
	"github.com/spf13/cobra"
)

var upgradeCmd = &cobra.Command{
	Use:   "upgrade <servicecode> --version <version> (--node <address>[,...] | --group <group-name>[,...] | --all)",
	Short: "Upgrade cache nodes of an Arcus cluster to a target version",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		version, _ := cmd.Flags().GetString("version")
		nodeAddresses, _ := cmd.Flags().GetStringSlice("node")
		groupNames, _ := cmd.Flags().GetStringSlice("group")
		all, _ := cmd.Flags().GetBool("all")
		return cluster.Upgrade(args[0], version, nodeAddresses, groupNames, all)
	},
}

func init() {
	upgradeCmd.Flags().String("version", "", "target version to upgrade to")
	upgradeCmd.Flags().StringSlice("node", nil, "comma-separated addresses of the nodes to upgrade (community edition only)")
	upgradeCmd.Flags().StringSlice("group", nil, "comma-separated names of the groups to upgrade (enterprise edition only)")
	upgradeCmd.Flags().Bool("all", false, "upgrade all cache nodes not yet running the target version")

	_ = upgradeCmd.MarkFlagRequired("version")
	upgradeCmd.MarkFlagsOneRequired("node", "group", "all")
	upgradeCmd.MarkFlagsMutuallyExclusive("node", "group", "all")
}
