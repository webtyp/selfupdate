package updates

import (
	"errors"

	"webtyp.com/model"
)

var (
	// ErrNoUpdateService: updates.New was called with a nil UpdateService.
	ErrNoUpdateService = errors.New("updates: the update service is not configured")
	// ErrNoSignedInBrowserCount: updates.New was called with a nil signedInBrowserCount function.
	ErrNoSignedInBrowserCount = errors.New("updates: the count of signed-in browsers is required")
	// ErrNoDatabase: updates.New was called with a nil database or ID generator.
	ErrNoDatabase = errors.New("updates: the database and the id generator are required")
)

const (
	// ErrUpdateServiceDown: the supervisor did not answer or rejected the request.
	ErrUpdateServiceDown model.Conflict = "updates: the update service does not answer"
	// ErrNothingPending: apply was requested with no waiting version.
	ErrNothingPending model.Conflict = "updates: no version is waiting to be applied"
)

// mapServiceErr maps transport/unknown errors to ErrUpdateServiceDown while preserving ErrNothingPending.
func mapServiceErr(err error) error {
	if err == nil || errors.Is(err, ErrNothingPending) || errors.Is(err, ErrUpdateServiceDown) {
		return err
	}
	return ErrUpdateServiceDown
}
