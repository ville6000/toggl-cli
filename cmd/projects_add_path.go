package cmd

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/ville6000/toggl-cli/internal/config"
)

func newProjectsAddPathCmd(v *viper.Viper) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add-path [project_name]",
		Short: "Save project path to be used with start command",
		Long:  "",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()

			token, workspaceID, err := config.TokenAndWorkspace(v)
			if err != nil {
				return fmt.Errorf("failed to get configuration: %w", err)
			}

			projectName := args[0]
			// The link is saved under projects.<name>, and viper splits keys on
			// ".", so example.com would be saved as nested keys start never finds.
			if strings.Contains(projectName, ".") {
				return fmt.Errorf("can't link project %q: a project name with a \".\" can't be saved in the config file; "+
					"use 'toggl-cli start -p %s' for it instead", projectName, projectName)
			}

			currentPath, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("failed to get current path: %w", err)
			}

			client := newTogglClient(v, token)

			var projectID int
			if projectName != "" {
				projectID, err = client.ProjectIDByName(ctx, workspaceID, projectName)
				if err != nil {
					return fmt.Errorf("failed to get project ID: %w", err)
				}
			}

			key := fmt.Sprintf("projects.%s.paths", projectName)
			existingPaths := v.GetStringSlice(key)

			if slices.Contains(existingPaths, currentPath) {
				fmt.Fprintln(cmd.OutOrStdout(), "Path already exists for this project.")
				return nil
			}

			if err := saveConfig(v.ConfigFileUsed(), map[string]any{
				fmt.Sprintf("projects.%s.id", projectName): projectID,
				key: append(existingPaths, currentPath),
			}); err != nil {
				return fmt.Errorf("error saving configuration: %w", err)
			}

			fmt.Fprintln(cmd.OutOrStdout(), "Configuration saved successfully!")
			return nil
		},
	}

	return cmd
}
