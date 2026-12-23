package cmd

import (
	"emm/internal/app"
	"emm/pkg/utils"
	"fmt"

	"github.com/spf13/cobra"
)

// readPassword asks for a password without echo; tests replace it
var readPassword = utils.ReadPassword

func NewChangePasswordCommand(application *app.EMMApp) *cobra.Command {
	return &cobra.Command{
		Use:   "change-password",
		Short: "Change the password of the signed-in user.",
		Long:  "Change the password of the signed-in user. An account created by an administrator has a temporary password that must be changed with this command before anything else works.",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			if err := changePassword(application); err != nil {
				application.GetPrinter().Error(err)
			}
		},
	}
}

func changePassword(application *app.EMMApp) error {
	email, err := application.GetActiveUser()
	if err != nil {
		return fmt.Errorf("you need to login first")
	}
	current, err := readPassword("Current password: ")
	if err != nil {
		return err
	}
	newPwd, err := readPassword("New password: ")
	if err != nil {
		return err
	}
	again, err := readPassword("New password again: ")
	if err != nil {
		return err
	}
	if newPwd != again {
		return fmt.Errorf("the two new passwords differ")
	}
	if newPwd == current {
		return fmt.Errorf("the new password must differ from the current one")
	}
	if err := utils.ValidatePassword(newPwd, email); err != nil {
		return err
	}
	tk, err := application.GetCurrentUserToken()
	if err != nil {
		return err
	}
	return application.ChangePassword(tk, current, newPwd)
}
