package tests

import (
	"path/filepath"
	"testing"

	"webtyp.com/ghaction"
	"webtyp.com/gorelease"
	"webtyp.com/selfupdate"
)

// selfupdate is released by the one binary recipe (gorelease.BinaryRelease): the CLI binaries and the supervisor
// image, named pinned by digest inside the signed checksums (ResolveSupervisorImage reads it).
func TestReleaseWorkflowIsInSync(t *testing.T) {
	w := gorelease.BinaryRelease{Commands: []string{"selfupdate"}, Image: selfupdate.SupervisorImageName}.Workflow()
	path := filepath.Join("..", ".github", "workflows", "release.yml")
	if changed, err := ghaction.SyncWorkflow(path, w); err != nil {
		t.Fatal(err)
	} else if changed {
		t.Fatalf("%s was out of sync and has just been regenerated. Review the diff and commit it.", path)
	}
}
