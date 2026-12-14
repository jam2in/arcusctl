package cluster

import (
	"github.com/jam2in/arcusctl/internal/cluster"
	"github.com/spf13/cobra"
)

var scaleOutCmd = &cobra.Command{
	Use:   "scale-out <servicecode> <scale-out.yaml>",
	Short: "Add cache nodes or replication groups to an Arcus cluster",
	Args:  cobra.ExactArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		return cluster.ScaleOut(args[0], args[1])
	},
}
