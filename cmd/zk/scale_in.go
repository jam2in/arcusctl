package zk

import (
	"github.com/jam2in/arcusctl/internal/zk"
	"github.com/spf13/cobra"
)

var scaleInCmd = &cobra.Command{
	Use:   "scale-in <ensemble-name> --node <myid>[,...] [--purge]",
	Short: "Remove ZooKeeper servers from a running ensemble",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		myIDs, err := cmd.Flags().GetIntSlice("node")
		if err != nil {
			return err
		}
		purge, err := cmd.Flags().GetBool("purge")
		if err != nil {
			return err
		}
		return zk.ScaleIn(args[0], myIDs, purge)
	},
}

func init() {
	scaleInCmd.Flags().IntSlice("node", nil, "myid of the servers to remove, separated by commas")
	scaleInCmd.Flags().Bool("purge", false, "also remove the configuration, data and unused installation directory of the removed servers")
	_ = scaleInCmd.MarkFlagRequired("node") // fails only when the flag is not defined
}
