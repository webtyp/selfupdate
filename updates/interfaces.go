package updates

// UpdateStatus is the supervisor's current state, matching selfupdate.Status JSON.
type UpdateStatus struct {
	RunningVersion string `json:"version"`
	WaitingVersion string `json:"available,omitempty"`
	Phase          string `json:"phase"`
	Message        string `json:"message,omitempty"`
}

// UpdateService is what the app asks of the supervisor.
type UpdateService interface {
	UpdateStatus() (UpdateStatus, error)
	CheckForUpdate() error
	ApplyUpdate() error
}
