package zk

import (
	"fmt"

	"github.com/jam2in/arcusctl/internal/zk"
	"github.com/spf13/cobra"
)

var statusCmd = &cobra.Command{
	Use:   "status <ensemble-name>",
	Short: "Show status of a ZooKeeper ensemble",
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return fmt.Errorf("ensemble-name is required\nUsage: %s", cmd.UseLine())
		}
		return cobra.ExactArgs(1)(cmd, args)
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return zk.Status(args[0])
	},
}
