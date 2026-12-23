package cluster

import (
	"github.com/jam2in/arcusctl/internal/cluster"
	"github.com/spf13/cobra"
)

var syncZKCmd = &cobra.Command{
	Use:   "sync-zk <servicecode>[,...]",
	Short: "Sync saved ZooKeeper addresses for one or more Arcus clusters",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return cluster.SyncZK(args[0])
	},
}
