package cmd

import (
	"emm/internal/app"

	"github.com/spf13/cobra"
)

// NewKeyParentCommand: the developer's signing key (Q8-13).
func NewKeyParentCommand(application *app.EMMApp) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "key",
		Short: "Your release signing key",
	}

	cmd.AddCommand(
		&cobra.Command{
			Use:   "create",
			Short: "Create your signing key and register its public half",
			Args:  cobra.NoArgs,
			Run: func(cmd *cobra.Command, args []string) {
				tk, err := application.GetCurrentUserToken()
				if err == nil {
					err = application.CreateDeveloperKey(tk)
				}
				if err != nil {
					application.GetPrinter().Error(err)
				}
			},
		},
		&cobra.Command{
			Use:   "show",
			Short: "Print the public half of your signing key",
			Args:  cobra.NoArgs,
			Run: func(cmd *cobra.Command, args []string) {
				public, err := application.DeveloperPublicKey()
				if err != nil {
					application.GetPrinter().Error(err)
					return
				}
				application.GetPrinter().Info(public)
			},
		},
	)
	return cmd
}
