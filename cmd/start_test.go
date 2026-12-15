package cmd

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/spf13/viper"

	"github.com/ville6000/toggl-cli/internal/api"
)

// mockStartService implements StartService for testing.
type mockStartService struct {
	projectIDByName map[string]int
	projectIDErr    error
	createEntry     *api.TimeEntry
	createErr       error
	projectsMap     map[int]string
	projectsMapErr  error
}

func (m *mockStartService) ProjectIDByName(_ context.Context, _ int, name string) (int, error) {
	if m.projectIDErr != nil {
		return 0, m.projectIDErr
	}
	return m.projectIDByName[name], nil
}

func (m *mockStartService) CreateTimeEntry(_ context.Context, _ int, _ api.TimeEntry) (*api.TimeEntry, error) {
	return m.createEntry, m.createErr
}

func (m *mockStartService) ProjectNames(_ context.Context, _ int, _ ...int) (map[int]string, error) {
	return m.projectsMap, m.projectsMapErr
}

// ---------- runStart ----------

func TestRunStart_Success(t *testing.T) {
	mock := &mockStartService{
		createEntry: &api.TimeEntry{
			ID:          42,
			Description: "my task",
			ProjectID:   7,
			Start:       time.Now().Format(time.RFC3339),
		},
		projectsMap: map[int]string{7: "MyProject"},
	}

	var buf bytes.Buffer
	if err := runStart(t.Context(), &buf, io.Discard, mock, "my task", 1, 7, time.UTC); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	out := buf.String()

	if !strings.Contains(out, "my task") {
		t.Errorf("output missing description: %q", out)
	}
	if !strings.Contains(out, "MyProject") {
		t.Errorf("output missing project name: %q", out)
	}
}

func TestRunStart_CreateTimeEntryError(t *testing.T) {
	mock := &mockStartService{
		createErr: errors.New("API unavailable"),
	}

	err := runStart(t.Context(), io.Discard, io.Discard, mock, "task", 1, 7, time.UTC)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "failed to create time entry") {
		t.Errorf("unexpected error message: %q", err.Error())
	}
}

func TestRunStart_GetProjectsMapError(t *testing.T) {
	mock := &mockStartService{
		createEntry: &api.TimeEntry{
			ID:    1,
			Start: time.Now().Format(time.RFC3339),
		},
		projectsMapErr: errors.New("projects unavailable"),
	}

	// Project lookup failure is non-fatal: entry was already created.
	// The command should succeed and print a warning to stderr instead.
	var buf, errBuf bytes.Buffer
	if err := runStart(t.Context(), &buf, &errBuf, mock, "task", 1, 7, time.UTC); err != nil {
		t.Errorf("expected success despite projects lookup failure, got: %v", err)
	}
	out := buf.String()
	// Output should still contain the entry table even without project name.
	if !strings.Contains(out, "Current timer entry") {
		t.Errorf("expected entry table in output: %q", out)
	}
	// The warning belongs on stderr, away from the table on stdout.
	if warning := errBuf.String(); !strings.Contains(warning, "warning: failed to get projects") ||
		!strings.Contains(warning, "projects unavailable") {
		t.Errorf("expected the projects warning on stderr, got: %q", warning)
	}
	if strings.Contains(out, "warning:") {
		t.Errorf("warning leaked into stdout: %q", out)
	}
}

func TestRunStart_InvalidStartTime(t *testing.T) {
	mock := &mockStartService{
		createEntry: &api.TimeEntry{
			ID:    1,
			Start: "not-a-valid-time",
		},
		projectsMap: map[int]string{},
	}

	err := runStart(t.Context(), io.Discard, io.Discard, mock, "task", 1, 7, time.UTC)
	if err == nil {
		t.Fatal("expected error for invalid start time")
	}
	if !strings.Contains(err.Error(), "failed to parse start time") {
		t.Errorf("unexpected error message: %q", err.Error())
	}
}

func TestRunStart_RFC3339NanoStartTime(t *testing.T) {
	// API may return fractional seconds; ensure they parse correctly.
	start := time.Date(2024, 6, 15, 9, 30, 0, 123000000, time.UTC)
	mock := &mockStartService{
		createEntry: &api.TimeEntry{
			ID:          1,
			Description: "work",
			Start:       start.Format(time.RFC3339Nano),
		},
		projectsMap: map[int]string{},
	}

	var buf bytes.Buffer
	if err := runStart(t.Context(), &buf, io.Discard, mock, "work", 1, 0, time.UTC); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "15.06.2024") {
		t.Errorf("output missing formatted start date: %q", out)
	}
}

func TestRunStart_OutputContainsStartTime(t *testing.T) {
	start := time.Date(2024, 6, 15, 9, 30, 0, 0, time.UTC)
	mock := &mockStartService{
		createEntry: &api.TimeEntry{
			ID:          1,
			Description: "work",
			Start:       start.Format(time.RFC3339),
		},
		projectsMap: map[int]string{},
	}

	tokyo, err := time.LoadLocation(testTimezone)
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	var buf bytes.Buffer
	if err := runStart(t.Context(), &buf, io.Discard, mock, "work", 1, 0, tokyo); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	out := buf.String()

	// The API returns UTC; 09:30 UTC is 18:30 in Tokyo.
	if !strings.Contains(out, "15.06.2024 18:30") {
		t.Errorf("output missing start time in the configured timezone: %q", out)
	}
}

// ---------- findProjectNameFromConfig ----------

func TestFindProjectNameFromConfig_ExactMatch(t *testing.T) {
	v := viper.New()
	v.Set("projects.myproject.paths", []string{"/work/myproject"})

	name, err := findProjectNameFromConfig(v, "/work/myproject")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "myproject" {
		t.Errorf("got %q, want %q", name, "myproject")
	}
}

func TestFindProjectNameFromConfig_PrefixMatch(t *testing.T) {
	v := viper.New()
	v.Set("projects.myproject.paths", []string{"/work/myproject"})

	name, err := findProjectNameFromConfig(v, "/work/myproject/subdir")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if name != "myproject" {
		t.Errorf("got %q, want %q", name, "myproject")
	}
}

func TestFindProjectNameFromConfig_SiblingWithSamePrefixDoesNotMatch(t *testing.T) {
	v := viper.New()
	v.Set("projects.alpha.paths", []string{"/work/alpha"})

	if name, err := findProjectNameFromConfig(v, "/work/alpha-old/src"); err == nil {
		t.Errorf("got %q, want no match for a sibling directory", name)
	}
}

func TestFindProjectNameFromConfig_DeepestLinkedDirectoryWins(t *testing.T) {
	// Projects come out of a map in random order, so repeat to catch a
	// lookup that picks whichever comes first.
	for range 20 {
		v := viper.New()
		v.Set("projects.outer.paths", []string{"/work"})
		v.Set("projects.inner.paths", []string{"/work/inner"})

		name, err := findProjectNameFromConfig(v, "/work/inner/src")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if name != "inner" {
			t.Fatalf("got %q, want %q", name, "inner")
		}
	}
}

func TestFindProjectNameFromConfig_TrailingSeparatorInConfig(t *testing.T) {
	v := viper.New()
	v.Set("projects.myproject.paths", []string{"/work/myproject/"})

	for _, path := range []string{"/work/myproject", "/work/myproject/subdir"} {
		name, err := findProjectNameFromConfig(v, path)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", path, err)
		}
		if name != "myproject" {
			t.Errorf("%s: got %q, want %q", path, name, "myproject")
		}
	}
}

func TestFindProjectNameFromConfig_NoMatch(t *testing.T) {
	v := viper.New()
	v.Set("projects.myproject.paths", []string{"/work/myproject"})

	if _, err := findProjectNameFromConfig(v, "/work/other"); err == nil {
		t.Error("expected error for non-matching path")
	}
}

func TestFindProjectNameFromConfig_EmptyConfig(t *testing.T) {
	v := viper.New()

	if _, err := findProjectNameFromConfig(v, "/work/anything"); err == nil {
		t.Error("expected error with empty config")
	}
}

func TestFindProjectNameFromConfig_ProjectWithNoPaths(t *testing.T) {
	v := viper.New()
	v.Set("projects.myproject.paths", []string{})

	if _, err := findProjectNameFromConfig(v, "/work/myproject"); err == nil {
		t.Error("expected error when project has no paths configured")
	}
}

// ---------- findProjectIDForEntry ----------

func TestFindProjectIDForEntry_WithExplicitName(t *testing.T) {
	mock := &mockStartService{
		projectIDByName: map[string]int{"MyProject": 99},
	}

	id, name, err := findProjectIDForEntry(t.Context(), viper.New(), "MyProject", mock, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != 99 {
		t.Errorf("got id %d, want 99", id)
	}
	if name != "MyProject" {
		t.Errorf("got name %q, want %q", name, "MyProject")
	}
}

func TestFindProjectIDForEntry_ProjectNotFound(t *testing.T) {
	mock := &mockStartService{
		projectIDErr: errors.New("not found"),
	}

	if _, _, err := findProjectIDForEntry(t.Context(), viper.New(), "Missing", mock, 1); err == nil {
		t.Error("expected error for missing project")
	}
}

func TestFindProjectIDForEntry_EmptyNameNoConfig(t *testing.T) {
	v := viper.New()
	mock := &mockStartService{}

	_, _, err := findProjectIDForEntry(t.Context(), v, "", mock, 1)
	if err == nil {
		t.Error("expected error when no name and no config match")
	}
}

// ---------- getTicketNumberFromPath ----------

func TestGetTicketNumberFromPath(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		expected string
	}{
		{"path with numbers", "ticket-123", "123"},
		{"path with mixed characters", "abc-123-xyz", "123"},
		{"path with no numbers", "no-numbers", ""},
		{"hash prefixed ticket", "AB#1234", "1234"},
		{"underscore separated", "fix_4321_thing", "4321"},
		{"leading number", "123-fix-thing", "123"},
		{"trailing number", "fix-thing-123", "123"},
		{"same number twice", "123-fix-123", "123"},
		{"ambiguous: date and ticket", "proj-2024-fix-123", ""},
		{"ambiguous: two number groups", "abc-123-xyz-456", ""},
		{"ambiguous: adjacent groups", "a-1-2-b", ""},
		{"digits glued to letters", "php8", ""},
		{"version suffix", "v2", ""},
		{"version and ticket", "api-v3-1234", "1234"},
		{"dotted version", "release-2024.1", ""},
		{"empty path", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := getTicketNumberFromPath(tt.path, defaultTicketRe)
			if result != tt.expected {
				t.Errorf("getTicketNumberFromPath(%q) = %q, want %q", tt.path, result, tt.expected)
			}
		})
	}
}

func TestGetTicketNumberFromPath_CustomPattern(t *testing.T) {
	// A pattern capturing a full JIRA-style key rather than bare digits.
	re := regexp.MustCompile(`([A-Z]+-[0-9]+)`)

	if got := getTicketNumberFromPath("ABC-123-some-branch", re); got != "ABC-123" {
		t.Errorf("got %q, want %q", got, "ABC-123")
	}
	// Digits alone are no longer a candidate for this pattern.
	if got := getTicketNumberFromPath("ticket-123", re); got != "" {
		t.Errorf("got %q, want empty", got)
	}
}

func TestGetTicketNumberFromPath_PatternWithoutCaptureGroup(t *testing.T) {
	re := regexp.MustCompile(`[0-9]+`)

	if got := getTicketNumberFromPath("ticket-123", re); got != "123" {
		t.Errorf("got %q, want %q", got, "123")
	}
}

func TestGetTicketNumberFromPath_PatternMatchingEmptyString(t *testing.T) {
	// A degenerate user pattern must not spin forever.
	re := regexp.MustCompile(`[0-9]*`)

	done := make(chan string, 1)
	go func() { done <- getTicketNumberFromPath("ticket-123", re) }()

	select {
	case got := <-done:
		if got != "123" {
			t.Errorf("got %q, want %q", got, "123")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("getTicketNumberFromPath did not terminate")
	}
}

// ---------- ticketPattern ----------

func TestTicketPattern_DefaultWhenUnconfigured(t *testing.T) {
	v := viper.New()

	if got := ticketPattern(v, io.Discard, "myproject"); got != defaultTicketRe {
		t.Errorf("expected the default pattern, got %v", got)
	}
}

func TestTicketPattern_GlobalOverride(t *testing.T) {
	v := viper.New()
	v.Set("start.ticket_pattern", `([A-Z]+-[0-9]+)`)

	if got := getTicketNumberFromPath("ABC-123-fix", ticketPattern(v, io.Discard, "")); got != "ABC-123" {
		t.Errorf("got %q, want %q", got, "ABC-123")
	}
}

func TestTicketPattern_ProjectOverridesGlobal(t *testing.T) {
	v := viper.New()
	v.Set("start.ticket_pattern", `([A-Z]+-[0-9]+)`)
	v.Set("projects.myproject.ticket_pattern", `task-([0-9]+)`)

	if got := getTicketNumberFromPath("task-987-ABC-123", ticketPattern(v, io.Discard, "myproject")); got != "987" {
		t.Errorf("got %q, want %q", got, "987")
	}
	// A project without its own pattern still gets the global one.
	if got := getTicketNumberFromPath("task-987-ABC-123", ticketPattern(v, io.Discard, "other")); got != "ABC-123" {
		t.Errorf("got %q, want %q", got, "ABC-123")
	}
}

func TestTicketPattern_InvalidFallsBackToDefault(t *testing.T) {
	v := viper.New()
	v.Set("start.ticket_pattern", `([0-9]+`)

	var errOut bytes.Buffer
	if got := ticketPattern(v, &errOut, ""); got != defaultTicketRe {
		t.Errorf("expected fallback to the default pattern, got %v", got)
	}
	if !strings.Contains(errOut.String(), "warning: invalid start.ticket_pattern") {
		t.Errorf("expected a warning about the invalid pattern, got %q", errOut.String())
	}
}

// ---------- getDescription ----------

func TestGetDescriptionWithArgs(t *testing.T) {
	var errOut bytes.Buffer
	result := getDescription(viper.New(), &errOut, []string{"test description"}, "")
	if result != "test description" {
		t.Errorf("getDescription() with args = %s, want %s", result, "test description")
	}
	if errOut.Len() != 0 {
		t.Errorf("unexpected warning: %q", errOut.String())
	}
}

func TestGetDescriptionWarnsWhenNotDetected(t *testing.T) {
	v := viper.New()

	tests := []struct {
		dir      string
		expected string
		warn     bool
	}{
		{"ticket-123", "123", false},
		{"proj-2024-fix-123", "", true},
		{"no-numbers", "", true},
	}

	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir(tt.dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			t.Chdir(tt.dir)

			var errOut bytes.Buffer
			if got := getDescription(v, &errOut, nil, ""); got != tt.expected {
				t.Errorf("getDescription() in %q = %q, want %q", tt.dir, got, tt.expected)
			}

			warned := strings.Contains(errOut.String(), "could not detect a ticket number")
			if warned != tt.warn {
				t.Errorf("warning printed = %v, want %v (output %q)", warned, tt.warn, errOut.String())
			}
			if tt.warn && !strings.Contains(errOut.String(), tt.dir) {
				t.Errorf("warning should name the directory %q, got %q", tt.dir, errOut.String())
			}
		})
	}
}

func TestDetectDescriptionFromCurrentPath(t *testing.T) {
	v := viper.New()

	tests := []struct {
		dir      string
		expected string
	}{
		{"ticket-123", "123"},
		{"proj-2024-fix-123", ""},
	}

	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.Mkdir(tt.dir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			t.Chdir(tt.dir)

			if got, _ := detectDescriptionFromCurrentPath(v, io.Discard, ""); got != tt.expected {
				t.Errorf("detectDescriptionFromCurrentPath() in %q = %q, want %q", tt.dir, got, tt.expected)
			}
		})
	}
}
