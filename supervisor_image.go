package selfupdate

import (
	"errors"

	"webtyp.com/update"
	"webtyp.com/update/keyless"
)

// The supervisor's own distribution: SupervisorRepo's release workflow (gorelease.BinaryRelease with Image) pushes
// SupervisorImageName and signs, keyless, the checksums that list update.ImageAsset: the image pinned by digest.
const (
	SupervisorRepo      = "webtyp/selfupdate"
	SupervisorImageName = "ghcr.io/webtyp/selfupdate"
)

// ErrSupervisorRelease: the latest supervisor release lacks the image, checksums or signature assets.
var ErrSupervisorRelease = errors.New("selfupdate: the supervisor release has no signed image.txt")

// VerifyRelease checks that bundle signs sums for the workflow w at tag; keyless.Verify is the production one.
type VerifyRelease func(sums, bundle []byte, w update.Workflow, tag string) error

// ResolveSupervisorImage returns the supervisor image of rel's latest release, pinned by digest, only after verify
// accepts the signature of SupervisorRepo's release workflow for that tag and image.txt matches the signed checksums.
// A server never runs a moving tag such as :latest.
// Example: ref, err := selfupdate.ResolveSupervisorImage(selfupdate.GitHub{Repo: selfupdate.SupervisorRepo}, keyless.Verify)
func ResolveSupervisorImage(rel Releases, verify VerifyRelease) (string, error) {
	r, err := rel.Latest()
	if err != nil {
		return "", err
	}
	files := map[string][]byte{update.ImageAsset: nil, update.ChecksumsAsset: nil, update.ChecksumsBundleAsset: nil}
	for _, a := range r.Assets {
		if _, wanted := files[a.Name]; !wanted {
			continue
		}
		b, err := rel.Download(a)
		if err != nil {
			return "", err
		}
		files[a.Name] = b
	}
	for _, b := range files {
		if b == nil {
			return "", ErrSupervisorRelease
		}
	}
	if err := verify(files[update.ChecksumsAsset], files[update.ChecksumsBundleAsset], update.ReleaseOf(SupervisorRepo), r.Tag); err != nil {
		return "", err
	}
	if err := update.VerifyChecksum(update.ImageAsset, files[update.ImageAsset], files[update.ChecksumsAsset]); err != nil {
		return "", err
	}
	return update.PinnedImage(files[update.ImageAsset], SupervisorImageName)
}

// supervisorImage is the image Install writes: cfg.SupervisorImage when given (it must be SupervisorImageName pinned
// by digest), else the latest signed supervisor release.
func supervisorImage(cfg InstallConfig) (string, error) {
	if cfg.SupervisorImage != "" {
		return update.PinnedImage([]byte(cfg.SupervisorImage), SupervisorImageName)
	}
	rel := cfg.SupervisorReleases
	if rel == nil {
		rel = GitHub{Repo: SupervisorRepo}
	}
	verify := cfg.VerifyRelease
	if verify == nil {
		verify = keyless.Verify
	}
	return ResolveSupervisorImage(rel, verify)
}
