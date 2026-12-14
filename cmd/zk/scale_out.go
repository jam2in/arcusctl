package zk

import (
	"github.com/jam2in/arcusctl/internal/zk"
	"github.com/spf13/cobra"
)

var scaleOutCmd = &cobra.Command{
	Use:   "scale-out <ensemble-name> <scale-out.yaml>",
	Short: "Add ZooKeeper servers to a running ensemble",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return zk.ScaleOut(args[0], args[1])
	},
}
