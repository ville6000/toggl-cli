package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Workspaces returns the workspaces the user belongs to.
func (c *Client) Workspaces(ctx context.Context) ([]Workspace, error) {
	workspaces, err := call[[]Workspace](ctx, c, http.MethodGet, "/workspaces", nil)
	if err != nil {
		return nil, err
	}

	return *workspaces, nil
}

// CurrentTimeEntry returns the running time entry. When nothing is running
// the returned entry has a zero ID.
func (c *Client) CurrentTimeEntry(ctx context.Context) (*TimeEntryItem, error) {
	return call[TimeEntryItem](ctx, c, http.MethodGet, "/me/time_entries/current", nil)
}

// TimeEntry returns the user's time entry with the given ID.
func (c *Client) TimeEntry(ctx context.Context, id int) (*TimeEntryItem, error) {
	return call[TimeEntryItem](ctx, c, http.MethodGet, fmt.Sprintf("/me/time_entries/%d", id), nil)
}

// CreateTimeEntry creates entry in the given workspace and returns it as
// stored by Toggl.
func (c *Client) CreateTimeEntry(ctx context.Context, workspaceID int, entry TimeEntry) (*TimeEntry, error) {
	return call[TimeEntry](ctx, c, http.MethodPost, fmt.Sprintf("/workspaces/%d/time_entries", workspaceID), entry)
}

// NewTimeEntry returns a running time entry, started now, ready to be passed
// to CreateTimeEntry.
func NewTimeEntry(description string, workspaceID, projectID int, billable bool) TimeEntry {
	return TimeEntry{
		CreatedWith: "toggl-cli",
		Description: description,
		Tags:        []string{},
		Billable:    billable,
		WorkspaceID: workspaceID,
		Duration:    -1,
		Start:       time.Now().Format(time.RFC3339),
		Stop:        nil,
		ProjectID:   projectID,
	}
}

// StopTimeEntry stops the running entry entryID and returns the stopped entry.
func (c *Client) StopTimeEntry(ctx context.Context, workspaceID int, entryID int) (*TimeEntryItem, error) {
	endpoint := fmt.Sprintf("/workspaces/%d/time_entries/%d/stop", workspaceID, entryID)
	return call[TimeEntryItem](ctx, c, http.MethodPatch, endpoint, nil)
}

// UpdateTimeEntry replaces the fields of entry entryID with entry and returns
// the updated entry.
func (c *Client) UpdateTimeEntry(ctx context.Context, workspaceID int, entryID int, entry TimeEntry) (*TimeEntryItem, error) {
	endpoint := fmt.Sprintf("/workspaces/%d/time_entries/%d", workspaceID, entryID)
	return call[TimeEntryItem](ctx, c, http.MethodPut, endpoint, entry)
}

// Projects returns the projects in the workspace, from the cache when it holds
// a fresh copy, otherwise from the API (refreshing the cache).
func (c *Client) Projects(ctx context.Context, workspaceID int) ([]Project, error) {
	projects, _, err := c.projects(ctx, workspaceID)
	return projects, err
}

// RefreshProjects fetches the workspace's projects from the API, bypassing
// and then updating the cache.
func (c *Client) RefreshProjects(ctx context.Context, workspaceID int) ([]Project, error) {
	projects, err := call[[]Project](ctx, c, http.MethodGet, fmt.Sprintf("/workspaces/%d/projects", workspaceID), nil)
	if err != nil {
		return nil, err
	}

	// The cache is best-effort: a failed write only means the next call
	// fetches the projects again.
	if c.Cache != nil {
		_ = c.Cache.SaveProjects(workspaceID, *projects)
	}

	return *projects, nil
}

// CreateProject creates an active project named name in the workspace and
// returns it as stored by Toggl. A fresh cached project list gains the new
// project, so it shows up without a refresh.
func (c *Client) CreateProject(ctx context.Context, workspaceID int, name string) (*Project, error) {
	endpoint := fmt.Sprintf("/workspaces/%d/projects", workspaceID)
	created, err := call[Project](ctx, c, http.MethodPost, endpoint, NewProject{Name: name, Active: true})
	if err != nil {
		return nil, err
	}

	// The cache is best-effort: a stale or missing one is refetched anyway.
	if c.Cache != nil {
		if cached, err := c.Cache.Projects(workspaceID); err == nil {
			_ = c.Cache.SaveProjects(workspaceID, append(cached, *created))
		}
	}

	return created, nil
}

// projects is Projects, also reporting whether the list came from the cache
// and so may be missing projects created since it was saved.
func (c *Client) projects(ctx context.Context, workspaceID int) ([]Project, bool, error) {
	if c.Cache != nil {
		if cached, err := c.Cache.Projects(workspaceID); err == nil {
			return cached, true, nil
		}
	}

	projects, err := c.RefreshProjects(ctx, workspaceID)
	return projects, false, err
}

// ProjectIDByName returns the ID of the project whose name matches
// projectName, ignoring case. A name missing from the cached list is looked
// up again from the API, so a project created since the cache was saved is
// still found.
func (c *Client) ProjectIDByName(ctx context.Context, workspaceID int, projectName string) (int, error) {
	projects, cached, err := c.projects(ctx, workspaceID)
	if err != nil {
		return 0, err
	}

	if id, ok := projectIDByName(projects, projectName); ok {
		return id, nil
	}

	if cached {
		if projects, err = c.RefreshProjects(ctx, workspaceID); err != nil {
			return 0, err
		}
		if id, ok := projectIDByName(projects, projectName); ok {
			return id, nil
		}
	}

	return 0, fmt.Errorf("project '%s' not found", projectName)
}

func projectIDByName(projects []Project, name string) (int, bool) {
	for _, project := range projects {
		if strings.EqualFold(project.Name, name) {
			return project.ID, true
		}
	}

	return 0, false
}

// TimeEntries returns the user's time entries between from and to. Either
// bound may be nil, leaving the range to the API's default.
func (c *Client) TimeEntries(ctx context.Context, from, to *time.Time) ([]TimeEntryItem, error) {
	// RFC3339 instants rather than bare dates: a bare date is interpreted as
	// UTC by the API, which pulls in entries from the neighbouring local day.
	query := url.Values{}
	if from != nil {
		query.Set("start_date", from.Format(time.RFC3339))
	}
	if to != nil {
		query.Set("end_date", to.Format(time.RFC3339))
	}

	endpoint := "/me/time_entries"
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	timeEntries, err := call[[]TimeEntryItem](ctx, c, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}

	return *timeEntries, nil
}

// ProjectNames returns the workspace's project names keyed by project ID.
// needed lists the project IDs the caller is about to look up: when the
// cached list lacks any of them (a project created or renamed since it was
// saved), the names are fetched again from the API. ID 0, no project, is
// never looked up.
func (c *Client) ProjectNames(ctx context.Context, workspaceID int, needed ...int) (map[int]string, error) {
	projects, cached, err := c.projects(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	names := projectNames(projects)
	if cached && !hasAll(names, needed) {
		if projects, err = c.RefreshProjects(ctx, workspaceID); err != nil {
			return nil, err
		}
		names = projectNames(projects)
	}

	return names, nil
}

func projectNames(projects []Project) map[int]string {
	names := make(map[int]string, len(projects))
	for _, project := range projects {
		names[project.ID] = project.Name
	}

	return names
}

// hasAll reports whether names has every non-zero ID in ids.
func hasAll(names map[int]string, ids []int) bool {
	for _, id := range ids {
		if _, ok := names[id]; id != 0 && !ok {
			return false
		}
	}

	return true
}

// call sends a request to endpoint with c's API token, body (when not nil)
// encoded as JSON, and returns the JSON response decoded into a new T.
func call[T any](ctx context.Context, c *Client, method, endpoint string, body any) (*T, error) {
	req, err := newJSONRequest(ctx, method, c.BaseURL+endpoint, body)
	if err != nil {
		return nil, err
	}

	// Toggl takes the API token as the user name, with "api_token" as password.
	req.SetBasicAuth(c.AuthToken, "api_token")

	var result T
	if err := doJSON(c.HTTPClient, req, &result); err != nil {
		return nil, err
	}

	return &result, nil
}
