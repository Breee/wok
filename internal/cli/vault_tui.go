package cli

import (
	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

func vaultTUICommand(load func() (*config.Config, error), configDir ...func() string) *cobra.Command {
	return &cobra.Command{
		Use: "tui", Short: "Open WOK on the Vault view", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := "config"
			if len(configDir) > 0 {
				dir = configDir[0]()
			}
			return runTUI(cmd, dir, "vault", load)
		},
	}
}
