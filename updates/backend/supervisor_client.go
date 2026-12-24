package backend

import (
	"encoding/json"
	"net/http"
	"strings"

	"webtyp.com/selfupdate/updates"
)

// SupervisorURL is the internal Docker Compose address of the selfupdate supervisor.
const SupervisorURL = "http://selfupdate:8080"

const (
	pathStatus = "/status"
	pathCheck  = "/check"
	pathApply  = "/apply"
)

// SupervisorClient implements updates.UpdateService over HTTP against the selfupdate supervisor.
// Example: c := backend.NewSupervisorClient(backend.SupervisorURL, token)
type SupervisorClient struct {
	URL    string
	Token  string
	Client *http.Client
}

// NewSupervisorClient returns an HTTP client for the supervisor at url using bearer token.
func NewSupervisorClient(url, token string) *SupervisorClient {
	return &SupervisorClient{
		URL:    strings.TrimRight(url, "/"),
		Token:  token,
		Client: http.DefaultClient,
	}
}

// Supervised reports whether the app runs under a selfupdate supervisor: the install gives the app container its
// SUPERVISOR_TOKEN, a development server has none.
func (c *SupervisorClient) Supervised() bool { return c.Token != "" }

func (c *SupervisorClient) httpClient() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return http.DefaultClient
}

func (c *SupervisorClient) do(method, path string) (*http.Response, error) {
	req, err := http.NewRequest(method, c.URL+path, nil)
	if err != nil {
		return nil, updates.ErrUpdateServiceDown
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, updates.ErrUpdateServiceDown
	}
	return resp, nil
}

// UpdateStatus queries GET /status on the supervisor.
func (c *SupervisorClient) UpdateStatus() (updates.UpdateStatus, error) {
	resp, err := c.do(http.MethodGet, pathStatus)
	if err != nil {
		return updates.UpdateStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updates.UpdateStatus{}, updates.ErrUpdateServiceDown
	}
	var st updates.UpdateStatus
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		return updates.UpdateStatus{}, updates.ErrUpdateServiceDown
	}
	return st, nil
}

// CheckForUpdate triggers POST /check on the supervisor.
func (c *SupervisorClient) CheckForUpdate() error {
	resp, err := c.do(http.MethodPost, pathCheck)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return updates.ErrUpdateServiceDown
	}
	return nil
}

// ApplyUpdate triggers POST /apply on the supervisor.
func (c *SupervisorClient) ApplyUpdate() error {
	resp, err := c.do(http.MethodPost, pathApply)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusConflict:
		return updates.ErrNothingPending
	case resp.StatusCode >= http.StatusBadRequest:
		return updates.ErrUpdateServiceDown
	default:
		return nil
	}
}
