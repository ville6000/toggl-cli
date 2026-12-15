package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/ville6000/toggl-cli/internal/api"
)

func TestCurrentCommand_RendersTheRunningEntry(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	start := time.Now().Add(-15 * time.Minute).UTC()
	tokyo, err := time.LoadLocation(testTimezone)
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, api.TimeEntryItem{
		ID:          55,
		Description: "writing tests",
		ProjectID:   7,
		WorkspaceID: testWorkspaceID,
		Start:       start,
	})

	out, _, err := executeCommand(t, v, "current")
	if err != nil {
		t.Fatalf("current: %v", err)
	}

	// The start time is shown in the configured timezone, not UTC.
	localStart := start.In(tokyo).Format("02.01.2006 15:04")
	for _, want := range []string{"Current timer entry", "| ID ", "55", "writing tests", "Alpha", localStart} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestCurrentCommand_NoRunningEntry(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.stubProjects()
	// Toggl answers with a JSON null when nothing is running.
	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, json.RawMessage("null"))

	out, _, err := executeCommand(t, v, "current")
	if err != nil {
		t.Fatalf("current: %v", err)
	}

	if !strings.Contains(out, "No current timer entry.") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestStopCommand_StopsTheRunningEntry(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stopPath := fmt.Sprintf("/workspaces/%d/time_entries/55/stop", testWorkspaceID)
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, api.TimeEntryItem{
		ID:          55,
		Description: "writing tests",
		ProjectID:   7,
		WorkspaceID: testWorkspaceID,
		Start:       time.Date(2024, 3, 4, 1, 0, 0, 0, time.UTC),
	})
	stub.respond(http.MethodPatch, stopPath, http.StatusOK, api.TimeEntryItem{
		ID:          55,
		Description: "writing tests",
		Duration:    3600,
		ProjectID:   7,
		WorkspaceID: testWorkspaceID,
		Start:       time.Date(2024, 3, 4, 1, 0, 0, 0, time.UTC),
	})

	out, _, err := executeCommand(t, v, "stop")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}

	stub.onlyRequestFor(http.MethodPatch, stopPath)
	// 01:00 UTC is 10:00 in Tokyo.
	for _, want := range []string{"Stopped timer entry", "04.03.2024 10:00", "01:00:00", "writing tests", "Alpha"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestStopCommand_NothingRunning(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, json.RawMessage("null"))

	out, _, err := executeCommand(t, v, "stop")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}

	if !strings.Contains(out, "No current timer entry.") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestStopCommand_UsesTheWorkspaceOfTheRunningEntry(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	// The timer runs in another workspace than the configured default; only
	// that workspace can stop it, and only it lists the entry's project.
	const otherWorkspace = 777
	stopPath := fmt.Sprintf("/workspaces/%d/time_entries/55/stop", otherWorkspace)
	running := api.TimeEntryItem{
		ID:          55,
		Description: "writing tests",
		ProjectID:   9,
		WorkspaceID: otherWorkspace,
		Start:       time.Date(2024, 3, 4, 1, 0, 0, 0, time.UTC),
	}
	stopped := running
	stopped.Duration = 3600

	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, running)
	stub.respond(http.MethodPatch, stopPath, http.StatusOK, stopped)
	stub.respond(http.MethodGet, fmt.Sprintf("/workspaces/%d/projects", otherWorkspace), http.StatusOK,
		[]api.Project{{ID: 9, Name: "Beta"}})

	out, _, err := executeCommand(t, v, "stop")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}

	stub.onlyRequestFor(http.MethodPatch, stopPath)
	if !strings.Contains(out, "Beta") {
		t.Errorf("output missing project name %q:\n%s", "Beta", out)
	}
}

func TestCurrentCommand_NamesTheProjectFromTheEntrysWorkspace(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	const otherWorkspace = 777
	stub.respond(http.MethodGet, "/me/time_entries/current", http.StatusOK, api.TimeEntryItem{
		ID:          55,
		Description: "writing tests",
		ProjectID:   9,
		WorkspaceID: otherWorkspace,
		Start:       time.Now().Add(-15 * time.Minute).UTC(),
	})
	stub.respond(http.MethodGet, fmt.Sprintf("/workspaces/%d/projects", otherWorkspace), http.StatusOK,
		[]api.Project{{ID: 9, Name: "Beta"}})

	out, _, err := executeCommand(t, v, "current")
	if err != nil {
		t.Fatalf("current: %v", err)
	}

	if !strings.Contains(out, "Beta") {
		t.Errorf("output missing project name %q:\n%s", "Beta", out)
	}
}

func TestStartCommand_CreatesAnEntryForTheNamedProject(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	createPath := fmt.Sprintf("/workspaces/%d/time_entries", testWorkspaceID)
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.respond(http.MethodPost, createPath, http.StatusOK, api.TimeEntry{
		ID:          88,
		Description: "new work",
		ProjectID:   7,
		Start:       time.Now().Format(time.RFC3339),
	})

	out, _, err := executeCommand(t, v, "start", "new work", "--project", "Alpha")
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	var created api.TimeEntry
	stub.onlyRequestFor(http.MethodPost, createPath).decodeBody(t, &created)

	if created.Description != "new work" {
		t.Errorf("description: got %q, want %q", created.Description, "new work")
	}
	if created.ProjectID != 7 {
		t.Errorf("project id: got %d, want 7", created.ProjectID)
	}
	// A new entry is open-ended, which Toggl expects as a duration of -1.
	if created.Duration != -1 {
		t.Errorf("duration: got %d, want -1", created.Duration)
	}
	if created.WorkspaceID != testWorkspaceID {
		t.Errorf("workspace id: got %d, want %d", created.WorkspaceID, testWorkspaceID)
	}

	for _, want := range []string{"Current timer entry", "new work", "Alpha"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestStartCommand_UnknownProject(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})

	_, _, err := executeCommand(t, v, "start", "new work", "--project", "Ghost")
	if err == nil {
		t.Fatal("expected an error for an unknown project")
	}
	if !strings.Contains(err.Error(), "failed to find project ID") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestContinueCommand_UsesTheWorkspaceOfTheSelectedEntry(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	// The entry to continue lives in another workspace than the configured
	// default; its project id only exists there.
	const otherWorkspace = 777
	createPath := fmt.Sprintf("/workspaces/%d/time_entries", otherWorkspace)

	stub.stubHistory(
		api.TimeEntryItem{ID: 1, Description: "most recent", ProjectID: 9, WorkspaceID: otherWorkspace, Duration: 600, Start: time.Now().UTC()},
		api.TimeEntryItem{ID: 2, Description: "older", ProjectID: 7, WorkspaceID: testWorkspaceID, Duration: 600, Start: time.Now().UTC()},
	)
	stub.respond(http.MethodPost, createPath, http.StatusOK, api.TimeEntry{ID: 3})

	out, _, err := executeCommand(t, v, "continue")
	if err != nil {
		t.Fatalf("continue: %v", err)
	}

	var created api.TimeEntry
	stub.onlyRequestFor(http.MethodPost, createPath).decodeBody(t, &created)

	if created.WorkspaceID != otherWorkspace {
		t.Errorf("workspace id: got %d, want %d", created.WorkspaceID, otherWorkspace)
	}
	if created.ProjectID != 9 {
		t.Errorf("project id: got %d, want 9", created.ProjectID)
	}
	if created.Description != "most recent" {
		t.Errorf("description: got %q, want %q", created.Description, "most recent")
	}
	if !strings.Contains(out, "Continuing timer for: most recent") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestContinueCommand_SelectsEntryByIndex(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	createPath := fmt.Sprintf("/workspaces/%d/time_entries", testWorkspaceID)
	stub.stubHistory(
		api.TimeEntryItem{ID: 1, Description: "most recent", ProjectID: 7, WorkspaceID: testWorkspaceID, Duration: 600, Start: time.Now().UTC()},
		api.TimeEntryItem{ID: 2, Description: "older", ProjectID: 8, WorkspaceID: testWorkspaceID, Duration: 600, Start: time.Now().UTC()},
	)
	stub.respond(http.MethodPost, createPath, http.StatusOK, api.TimeEntry{ID: 3})

	out, _, err := executeCommand(t, v, "continue", "--index", "1")
	if err != nil {
		t.Fatalf("continue --index 1: %v", err)
	}

	var created api.TimeEntry
	stub.onlyRequestFor(http.MethodPost, createPath).decodeBody(t, &created)

	if created.Description != "older" {
		t.Errorf("description: got %q, want %q", created.Description, "older")
	}
	if !strings.Contains(out, "Continuing timer for: older") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

// An ID picks the entry directly, even one older than the recent list.
func TestContinueCommand_SelectsEntryByID(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	createPath := fmt.Sprintf("/workspaces/%d/time_entries", testWorkspaceID)
	stub.respond(http.MethodGet, "/me/time_entries/4123", http.StatusOK, api.TimeEntryItem{
		ID: 4123, Description: "last month", ProjectID: 8, WorkspaceID: testWorkspaceID, Duration: 600,
	})
	stub.respond(http.MethodPost, createPath, http.StatusOK, api.TimeEntry{ID: 5})

	out, _, err := executeCommand(t, v, "continue", "--id", "4123")
	if err != nil {
		t.Fatalf("continue --id: %v", err)
	}

	var created api.TimeEntry
	stub.onlyRequestFor(http.MethodPost, createPath).decodeBody(t, &created)

	if created.Description != "last month" || created.ProjectID != 8 {
		t.Errorf("created %+v, want a copy of entry 4123", created)
	}
	if !strings.Contains(out, "Continuing timer for: last month") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestEntrySelection_RejectsBothIndexAndID(t *testing.T) {
	for _, args := range [][]string{
		{"continue", "--index", "1", "--id", "4123"},
		{"edit", "--index", "1", "--id", "4123", "-d", "x"},
	} {
		t.Run(args[0], func(t *testing.T) {
			v := setupCLITest(t, nil)

			_, _, err := executeCommand(t, v, args...)
			if err == nil || !strings.Contains(err.Error(), "none of the others can be") {
				t.Errorf("expected a mutually exclusive flags error, got %v", err)
			}
		})
	}
}

func TestContinueCommand_IndexOutOfRange(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.stubHistory(api.TimeEntryItem{ID: 1, Description: "only", WorkspaceID: testWorkspaceID, Duration: 600, Start: time.Now().UTC()})

	_, _, err := executeCommand(t, v, "continue", "--index", "5")
	if err == nil {
		t.Fatal("expected an error for an out of range index")
	}
	if !strings.Contains(err.Error(), "index 5 out of range") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestEditCommand_RecomputesDurationAroundANewStartTime(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	// 09:00 UTC is 18:00 in Tokyo, so "08:00" names an earlier time on the
	// same local day and the entry grows backwards.
	entryStart := time.Date(2024, 6, 1, 9, 0, 0, 0, time.UTC)
	updatePath := fmt.Sprintf("/workspaces/%d/time_entries/12", testWorkspaceID)

	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.stubHistory(utcEntry(12, entryStart, 3600, "review"))
	stub.respond(http.MethodPut, updatePath, http.StatusOK, api.TimeEntryItem{
		ID: 12, Description: "review", Duration: 39600, ProjectID: 7, WorkspaceID: testWorkspaceID,
		Start: time.Date(2024, 5, 31, 23, 0, 0, 0, time.UTC),
	})

	out, _, err := executeCommand(t, v, "edit", "--index", "0", "--start", "08:00")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}

	var updated api.TimeEntry
	stub.onlyRequestFor(http.MethodPut, updatePath).decodeBody(t, &updated)

	if want := "2024-06-01T08:00:00+09:00"; updated.Start != want {
		t.Errorf("start: got %q, want %q", updated.Start, want)
	}
	// The end time is pinned, so the duration stretches to meet it: 11 hours.
	if want := 39600; updated.Duration != want {
		t.Errorf("duration: got %d, want %d", updated.Duration, want)
	}
	if updated.Stop == nil {
		t.Fatal("stop time dropped: a stopped entry would become a running one")
	}
	if want := "2024-06-01T10:00:00Z"; *updated.Stop != want {
		t.Errorf("stop: got %q, want %q", *updated.Stop, want)
	}
	// The table shows the new start as the user typed it, in their timezone,
	// not as the UTC time the API returns (23:00 on the 31st).
	for _, want := range []string{"Stopped timer entry", "01.06.2024 08:00"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestEditCommand_SelectsEntryByID(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	updatePath := fmt.Sprintf("/workspaces/%d/time_entries/4123", testWorkspaceID)
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.respond(http.MethodGet, "/me/time_entries/4123", http.StatusOK,
		utcEntry(4123, time.Date(2024, 5, 2, 9, 0, 0, 0, time.UTC), 3600, "old text"))
	stub.respond(http.MethodPut, updatePath, http.StatusOK, api.TimeEntryItem{
		ID: 4123, Description: "new text", Duration: 3600, ProjectID: 7, WorkspaceID: testWorkspaceID,
		Start: time.Date(2024, 5, 2, 9, 0, 0, 0, time.UTC),
	})

	if _, _, err := executeCommand(t, v, "edit", "--id", "4123", "-d", "new text"); err != nil {
		t.Fatalf("edit --id: %v", err)
	}

	var updated api.TimeEntry
	stub.onlyRequestFor(http.MethodPut, updatePath).decodeBody(t, &updated)
	if updated.Description != "new text" {
		t.Errorf("description: got %q, want %q", updated.Description, "new text")
	}
}

func TestEditCommand_UpdatesDescriptionAndProject(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	updatePath := fmt.Sprintf("/workspaces/%d/time_entries/12", testWorkspaceID)
	stub.stubProjects(
		api.Project{ID: 7, Name: "Alpha"},
		api.Project{ID: 8, Name: "Beta"},
	)
	stub.stubHistory(utcEntry(12, time.Date(2024, 6, 1, 9, 0, 0, 0, time.UTC), 3600, "review"))
	stub.respond(http.MethodPut, updatePath, http.StatusOK, api.TimeEntryItem{
		ID: 12, Description: "pairing", Duration: 3600, ProjectID: 8, WorkspaceID: testWorkspaceID,
		Start: time.Date(2024, 6, 1, 9, 0, 0, 0, time.UTC),
	})

	out, _, err := executeCommand(t, v, "edit", "--description", "pairing", "--project", "Beta")
	if err != nil {
		t.Fatalf("edit: %v", err)
	}

	var updated api.TimeEntry
	stub.onlyRequestFor(http.MethodPut, updatePath).decodeBody(t, &updated)

	if updated.Description != "pairing" {
		t.Errorf("description: got %q, want %q", updated.Description, "pairing")
	}
	if updated.ProjectID != 8 {
		t.Errorf("project id: got %d, want 8", updated.ProjectID)
	}
	if !strings.Contains(out, "pairing") || !strings.Contains(out, "Beta") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestEditCommand_RequiresSomethingToChange(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	_, _, err := executeCommand(t, v, "edit", "--index", "0")
	if err == nil {
		t.Fatal("expected an error when no field is given")
	}
	if !strings.Contains(err.Error(), "at least one of --description, --project or --start") {
		t.Errorf("unexpected error: %v", err)
	}
	if len(stub.requestsFor(http.MethodGet, "/me/time_entries")) != 0 {
		t.Error("edit called the API before validating its flags")
	}
}

func TestWorkspacesCommand_ListsWorkspaces(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.respond(http.MethodGet, "/workspaces", http.StatusOK, []api.Workspace{
		{ID: 1, Name: "Personal"},
		{ID: 2, Name: "Work"},
	})

	out, _, err := executeCommand(t, v, "workspaces")
	if err != nil {
		t.Fatalf("workspaces: %v", err)
	}

	for _, want := range []string{"ID: 1, Name: Personal", "ID: 2, Name: Work"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestProjectsListCommand_ListsProjects(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	stub.stubProjects(
		api.Project{ID: 7, Name: "Alpha"},
		api.Project{ID: 8, Name: "Beta"},
	)

	out, _, err := executeCommand(t, v, "projects", "list")
	if err != nil {
		t.Fatalf("projects list: %v", err)
	}

	for _, want := range []string{"Project list", "Alpha", "Beta"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestProjectsAddCommand_CreatesTheProject(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	projectsPath := fmt.Sprintf("/workspaces/%d/projects", testWorkspaceID)
	stub.respond(http.MethodPost, projectsPath, http.StatusOK, api.Project{ID: 9, Name: "Gamma"})

	out, _, err := executeCommand(t, v, "projects", "add", "Gamma")
	if err != nil {
		t.Fatalf("projects add: %v", err)
	}

	var body api.NewProject
	stub.onlyRequestFor(http.MethodPost, projectsPath).decodeBody(t, &body)
	if body.Name != "Gamma" || !body.Active {
		t.Errorf("request body: got %+v", body)
	}
	if !strings.Contains(out, "Created project Gamma (ID 9)") {
		t.Errorf("unexpected output:\n%s", out)
	}
}

func TestProjectsAddCommand_ReportsAPIErrors(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	projectsPath := fmt.Sprintf("/workspaces/%d/projects", testWorkspaceID)
	stub.respond(http.MethodPost, projectsPath, http.StatusBadRequest, "Name has already been taken")

	_, _, err := executeCommand(t, v, "projects", "add", "Gamma")
	if err == nil || !strings.Contains(err.Error(), "already been taken") {
		t.Errorf("expected the API error, got: %v", err)
	}
}

func TestProjectsAddCommand_RejectsAnEmptyName(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	if _, _, err := executeCommand(t, v, "projects", "add", "  "); err == nil {
		t.Error("expected an error for an empty name")
	}
}

func TestCommands_ReportMissingConfiguration(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"history", []string{"history"}, "failed to get configuration"},
		{"current", []string{"current"}, "failed to get configuration"},
		{"stop", []string{"stop"}, "failed to get configuration"},
		{"continue", []string{"continue"}, "failed to get configuration"},
		{"start", []string{"start", "task"}, "failed to get configuration"},
		{"workspaces", []string{"workspaces"}, "failed to get API token"},
		{"projects list", []string{"projects", "list"}, "failed to get configuration"},
		{"projects add", []string{"projects", "add", "Gamma"}, "failed to get configuration"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// No stub and no config: nothing may reach the network.
			stub := newAPIStub(t)
			v := setupCLITest(t, stub)
			resetConfig(t, v)

			_, _, err := executeCommand(t, v, tt.args...)
			if err == nil {
				t.Fatal("expected an error without configuration")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("unexpected error: %v", err)
			}
			if len(stub.requestsFor(http.MethodGet, "/me/time_entries")) != 0 {
				t.Error("command called the API despite missing configuration")
			}
		})
	}
}

// resetConfig clears the Toggl credentials while keeping the stub base URL, so
// a command that ignores the missing config fails loudly instead of reaching
// the real API.
func resetConfig(t *testing.T, v *viper.Viper) {
	t.Helper()
	v.Set("toggl.token", "")
	v.Set("toggl.workspace_id", 0)
}

func TestConfigCommand_WritesTheConfigFile(t *testing.T) {
	v := setupCLITest(t, nil)

	input := strings.Join([]string{
		"my-token",
		"4242",
		"Asia/Tokyo",
		"",
	}, "\n")

	out, _, err := executeCommandWithInput(t, v, input, "config")
	if err != nil {
		t.Fatalf("config: %v", err)
	}

	if !strings.Contains(out, "Configuration saved successfully!") {
		t.Errorf("unexpected output:\n%s", out)
	}

	configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "toggl-cli", "config.yaml")
	written, err := os.ReadFile(configPath) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read written config: %v", err)
	}

	for _, want := range []string{"my-token", "4242", "Asia/Tokyo"} {
		if !strings.Contains(string(written), want) {
			t.Errorf("config file missing %q:\n%s", want, written)
		}
	}

	// The file holds an API token, so it must not be readable by anyone else.
	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat written config: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config file permissions: got %#o, want 0600", perm)
	}
}

func TestConfigCommand_RejectsAnInvalidTimezone(t *testing.T) {
	v := setupCLITest(t, nil)

	_, _, err := executeCommandWithInput(t, v, "my-token\n4242\nNot/AZone\n\n", "config")
	if err == nil {
		t.Fatal("expected an error for an invalid timezone")
	}
	if !strings.Contains(err.Error(), "invalid timezone") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestConfigCommand_WritesTheFileNamedByTheConfigFlag(t *testing.T) {
	setupCLITest(t, nil)
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "custom.yaml")
	if err := os.WriteFile(configFile, []byte("toggl:\n  token: old-token\n"), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	if _, _, err := executeCommandWithInput(t, v, "new-token\n4242\n\n", "config", "--config", configFile); err != nil {
		t.Fatalf("config --config: %v", err)
	}

	written, err := os.ReadFile(configFile) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	if !strings.Contains(string(written), "new-token") {
		t.Errorf("config file missing the new token:\n%s", written)
	}

	defaultPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "toggl-cli", "config.yaml")
	if _, err := os.Stat(defaultPath); err == nil {
		t.Errorf("config wrote the default file %s instead of only the --config one", defaultPath)
	}
}

func TestRootCommand_ReadsTheConfigFileNamedByTheConfigFlag(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	// Preset values outrank a config file, so start from an empty
	// configuration: this test is about the file actually being read.
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := fmt.Sprintf(
		"toggl:\n  token: file-token\n  workspace_id: %d\n  timezone: %s\n  base_url: %s\n",
		testWorkspaceID, testTimezone, stub.server.URL,
	)
	if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	stub.respond(http.MethodGet, "/workspaces", http.StatusOK, []api.Workspace{{ID: 1, Name: "Personal"}})

	out, _, err := executeCommand(t, v, "workspaces", "--config", configFile)
	if err != nil {
		t.Fatalf("workspaces --config: %v", err)
	}

	if !strings.Contains(out, "ID: 1, Name: Personal") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if got := stub.onlyRequestFor(http.MethodGet, "/workspaces").Path; got != "/workspaces" {
		t.Errorf("unexpected request path %q", got)
	}
}

func TestStartCommand_DetectsProjectAndTicketFromTheWorkingDirectory(t *testing.T) {
	stub := newAPIStub(t)
	v := setupCLITest(t, stub)

	// A checkout under a configured project path, in a directory named after
	// the ticket being worked on.
	workDir := filepath.Join(t.TempDir(), "ticket-4711")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Chdir(workDir)
	v.Set("projects", map[string]any{
		"Alpha": map[string]any{"paths": []string{filepath.Dir(workDir)}},
	})

	createPath := fmt.Sprintf("/workspaces/%d/time_entries", testWorkspaceID)
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})
	stub.respond(http.MethodPost, createPath, http.StatusOK, api.TimeEntry{
		ID: 88, Description: "4711", ProjectID: 7, Start: time.Now().Format(time.RFC3339),
	})

	if _, _, err := executeCommand(t, v, "start"); err != nil {
		t.Fatalf("start: %v", err)
	}

	var created api.TimeEntry
	stub.onlyRequestFor(http.MethodPost, createPath).decodeBody(t, &created)

	if created.ProjectID != 7 {
		t.Errorf("project id: got %d, want 7 (from the configured path mapping)", created.ProjectID)
	}
	if created.Description != "4711" {
		t.Errorf("description: got %q, want %q (the ticket in the directory name)", created.Description, "4711")
	}
}

// Credentials can come from the environment alone, without a config file:
// the command succeeds only if both the token and the stub base URL are read.
func TestRootCommand_ReadsConfigFromTheEnvironment(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	// Preset values outrank the environment, so start from an empty
	// configuration: this test is about the variables actually being read.
	v := viper.New()

	t.Setenv("TOGGL_CLI_TOGGL_TOKEN", "env-token")
	t.Setenv("TOGGL_CLI_TOGGL_BASE_URL", stub.server.URL)

	stub.respond(http.MethodGet, "/workspaces", http.StatusOK, []api.Workspace{{ID: 1, Name: "Personal"}})

	out, _, err := executeCommand(t, v, "workspaces")
	if err != nil {
		t.Fatalf("workspaces: %v", err)
	}
	if !strings.Contains(out, "Personal") {
		t.Errorf("output missing the workspace:\n%s", out)
	}
}

func TestProjectsAddPathCommand_AppendsTheWorkingDirectory(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	// The command writes the config back out, so it has to be driven from a
	// real file rather than preset values.
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := fmt.Sprintf(
		"toggl:\n  token: file-token\n  workspace_id: %d\n  timezone: %s\n  base_url: %s\n",
		testWorkspaceID, testTimezone, stub.server.URL,
	)
	if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	workDir := t.TempDir()
	t.Chdir(workDir)
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})

	out, _, err := executeCommand(t, v, "projects", "add-path", "Alpha", "--config", configFile)
	if err != nil {
		t.Fatalf("projects add-path: %v", err)
	}
	if !strings.Contains(out, "Configuration saved successfully!") {
		t.Errorf("unexpected output:\n%s", out)
	}

	written, err := os.ReadFile(configFile) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	// t.Chdir resolves symlinks on macOS, so compare against the real path.
	workDir, err = os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if !strings.Contains(string(written), workDir) {
		t.Errorf("config file missing the added path %q:\n%s", workDir, written)
	}
}

// A config file that was left world-readable (it holds the API token) is
// locked down to its owner when add-path rewrites it.
func TestProjectsAddPathCommand_RestrictsTheConfigFile(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := fmt.Sprintf(
		"toggl:\n  token: file-token\n  workspace_id: %d\n  timezone: %s\n  base_url: %s\n",
		testWorkspaceID, testTimezone, stub.server.URL,
	)
	if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	// Set the loose mode explicitly: WriteFile's mode is filtered by the umask.
	if err := os.Chmod(configFile, 0o644); err != nil { // #nosec G302 - the insecure starting state under test
		t.Fatalf("chmod config file: %v", err)
	}

	t.Chdir(t.TempDir())
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})

	if _, _, err := executeCommand(t, v, "projects", "add-path", "Alpha", "--config", configFile); err != nil {
		t.Fatalf("projects add-path: %v", err)
	}

	info, err := os.Stat(configFile)
	if err != nil {
		t.Fatalf("stat config file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config file permissions: got %#o, want 0600", perm)
	}
}

// A token supplied through the environment is kept out of files on purpose:
// rewriting the config must keep the file's own token.
func TestProjectsAddPathCommand_KeepsEnvironmentValuesOutOfTheFile(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := fmt.Sprintf(
		"toggl:\n  token: file-token\n  workspace_id: %d\n  base_url: %s\n",
		testWorkspaceID, stub.server.URL,
	)
	if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	t.Setenv("TOGGL_CLI_TOGGL_TOKEN", "env-token")

	t.Chdir(t.TempDir())
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})

	if _, _, err := executeCommand(t, v, "projects", "add-path", "Alpha", "--config", configFile); err != nil {
		t.Fatalf("projects add-path: %v", err)
	}

	written, err := os.ReadFile(configFile) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	if strings.Contains(string(written), "env-token") || !strings.Contains(string(written), "file-token") {
		t.Errorf("config file should keep file-token and not get env-token:\n%s", written)
	}
}

// With credentials only in the environment there is no config file or
// directory yet; add-path creates both.
func TestProjectsAddPathCommand_CreatesTheConfigFileWhenThereIsNone(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	v := viper.New()

	t.Setenv("TOGGL_CLI_TOGGL_TOKEN", "env-token")
	t.Setenv("TOGGL_CLI_TOGGL_WORKSPACE_ID", strconv.Itoa(testWorkspaceID))
	t.Setenv("TOGGL_CLI_TOGGL_BASE_URL", stub.server.URL)

	t.Chdir(t.TempDir())
	stub.stubProjects(api.Project{ID: 7, Name: "Alpha"})

	if _, _, err := executeCommand(t, v, "projects", "add-path", "Alpha"); err != nil {
		t.Fatalf("projects add-path: %v", err)
	}

	configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "toggl-cli", "config.yaml")
	written, err := os.ReadFile(configPath) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	workDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if !strings.Contains(string(written), workDir) {
		t.Errorf("config file missing the added path %q:\n%s", workDir, written)
	}
	if strings.Contains(string(written), "env-token") {
		t.Errorf("config file got the token from the environment:\n%s", written)
	}

	info, err := os.Stat(configPath)
	if err != nil {
		t.Fatalf("stat config file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("config file permissions: got %#o, want 0600", perm)
	}
}

// The whole line must be a positive workspace ID: a typo must not be saved as
// a different workspace, or as 0, which later reads as "not configured".
func TestConfigCommand_RejectsAnInvalidWorkspaceID(t *testing.T) {
	for _, workspace := range []string{"42 42", "4242x", "0", "-5", "abc"} {
		t.Run(workspace, func(t *testing.T) {
			v := setupCLITest(t, nil)

			_, _, err := executeCommandWithInput(t, v, "my-token\n"+workspace+"\n\n", "config")
			if err == nil || !strings.Contains(err.Error(), "invalid workspace ID") {
				t.Fatalf("expected an invalid workspace ID error, got: %v", err)
			}

			configPath := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "toggl-cli", "config.yaml")
			if _, err := os.Stat(configPath); err == nil {
				t.Errorf("config file written despite the invalid workspace ID")
			}
		})
	}
}

// Viper splits config keys on ".", so a link for "example.com" would be saved
// as nested keys that start never finds. add-path refuses it instead of
// reporting a save that doesn't work.
func TestProjectsAddPathCommand_RefusesProjectNamesWithADot(t *testing.T) {
	stub := newAPIStub(t)
	setupCLITest(t, stub)
	v := viper.New()

	configFile := filepath.Join(t.TempDir(), "config.yaml")
	contents := fmt.Sprintf(
		"toggl:\n  token: file-token\n  workspace_id: %d\n  base_url: %s\n",
		testWorkspaceID, stub.server.URL,
	)
	if err := os.WriteFile(configFile, []byte(contents), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}

	t.Chdir(t.TempDir())
	stub.stubProjects(api.Project{ID: 7, Name: "example.com"})

	_, _, err := executeCommand(t, v, "projects", "add-path", "example.com", "--config", configFile)
	if err == nil || !strings.Contains(err.Error(), "can't link project") {
		t.Fatalf("expected a refusal for a dotted project name, got: %v", err)
	}

	if n := len(stub.requestsFor(http.MethodGet, fmt.Sprintf("/workspaces/%d/projects", testWorkspaceID))); n != 0 {
		t.Errorf("command looked up the project (%d requests) before refusing it", n)
	}
	written, err := os.ReadFile(configFile) // #nosec G304 - path built from the test's own temp dir
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	if string(written) != contents {
		t.Errorf("config file changed:\n%s", written)
	}
}
