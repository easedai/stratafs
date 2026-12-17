package cmd

import (
	"fmt"
	"os"

	"github.com/neul-labs/stratafs/pkg/config"
	"github.com/neul-labs/stratafs/pkg/protocol"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use: "mcp", Short: "Serve MCP over stdio using the running local daemon",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if configDir != "" {
				if err := os.Setenv("STRATAFS_GLOBAL_DIR", configDir); err != nil {
					return err
				}
			}
			cfg, err := config.LoadConfig()
			if err != nil {
				return err
			}
			return protocol.RunStdio(cmd.Context(), fmt.Sprintf("http://127.0.0.1:%d/mcp", cfg.Server.MCPPort))
		},
	})
}
