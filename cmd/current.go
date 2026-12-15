package cmd

import (
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/ville6000/toggl-cli/internal/api"
	"github.com/ville6000/toggl-cli/internal/config"
	"github.com/ville6000/toggl-cli/internal/output"
)

func newCurrentCmd(v *viper.Viper) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "current",
		Short: "Get the current timer entry",
		Long:  "Get the current timer entry from Toggl.",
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

			projectsMap, err := client.ProjectNames(ctx, entryWorkspace(*currentEntry, workspaceID), currentEntry.ProjectID)
			if err != nil {
				return fmt.Errorf("failed to get projects: %w", err)
			}

			if currentEntry == nil || currentEntry.ID == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "No current timer entry.")
				return nil
			}

			outputEntry(cmd.OutOrStdout(), "Current timer entry", currentEntry, projectsMap, location)
			return nil
		},
	}

	return cmd
}

// outputEntry prints entry as a one-row table under title, with its start time
// in location (the API returns UTC). A running entry shows the time elapsed so
// far as its duration.
func outputEntry(out io.Writer, title string, entry *api.TimeEntryItem, projectsMap map[int]string, location *time.Location) {
	headers := []any{"ID", "Started At", "Duration", "Description", "Project"}
	rows := [][]any{{
		entry.ID,
		entry.Start.In(location).Format("02.01.2006 15:04"),
		output.FormatDuration(entryDuration(*entry, time.Now())),
		entry.Description,
		projectsMap[entry.ProjectID],
	}}

	output.RenderTable(out, title, headers, rows, nil)
}
