package cmd

import (
	"emm/internal/app"
	"emm/pkg/utils"
	"fmt"

	"github.com/spf13/cobra"
)

func NewUserCreateCommand(application *app.EMMApp) *cobra.Command {
	var email, handle, firstName, lastName string

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create a developer account with a temporary password.",
		Long:  "Create a developer account with a temporary password (asked for, never shown). The developer must change it on first login.",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if err := createDeveloper(cmd, application, email, handle, firstName, lastName); err != nil {
				application.GetPrinter().Error(err)
			}
		},
	}
	cmd.Flags().StringVar(&email, "email", "", "The developer's email")
	cmd.Flags().StringVar(&handle, "handle", "", "The developer's handle")
	cmd.Flags().StringVar(&firstName, "firstname", "", "The developer's first name")
	cmd.Flags().StringVar(&lastName, "lastname", "", "The developer's last name")
	for _, name := range []string{"email", "handle", "firstname", "lastname"} {
		_ = cmd.MarkFlagRequired(name)
	}
	return cmd
}

func createDeveloper(cmd *cobra.Command, application *app.EMMApp, email, handle, firstName, lastName string) error {
	if !utils.IsValidEmail(email) {
		return fmt.Errorf("invalid email provided")
	}
	pwd, err := readPassword("Temporary password: ")
	if err != nil {
		return err
	}
	if err := utils.ValidatePassword(pwd, email); err != nil {
		return err
	}
	tk, err := application.GetCurrentUserToken()
	if err != nil {
		return err
	}
	return application.CreateDeveloper(cmd.Context(), tk, email, handle, firstName, lastName, pwd)
}
