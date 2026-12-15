package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/ville6000/toggl-cli/internal/config"
)

func newStopCmd(v *viper.Viper) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stop",
		Short: "Stop the current timer entry",
		Long:  "",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()

			token, workspaceID, err := config.TokenAndWorkspace(v)
			if err != nil {
				return fmt.Errorf("failed to get configuration: %w", err)
			}

			location, err := config.Timezone(v)
			if err != nil {
				return err
			}

			client := newTogglClient(v, token)
			currentEntry, err := client.CurrentTimeEntry(ctx)
			if err != nil {
				return fmt.Errorf("failed to get current timer entry: %w", err)
			}

			if currentEntry == nil || currentEntry.ID == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No current timer entry.")
				return nil
			}

			wsID := entryWorkspace(*currentEntry, workspaceID)
			stoppedEntry, err := client.StopTimeEntry(ctx, wsID, currentEntry.ID)
			if err != nil {
				return fmt.Errorf("failed to stop time entry: %w", err)
			}

			projectsMap, err := client.ProjectNames(ctx, wsID, stoppedEntry.ProjectID)
			if err != nil {
				return fmt.Errorf("failed to get projects lookup map: %w", err)
			}

			outputEntry(cmd.OutOrStdout(), "Stopped timer entry", stoppedEntry, projectsMap, location)
			return nil
		},
	}

	return cmd
}
