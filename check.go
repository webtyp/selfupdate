package selfupdate

import (
	"errors"
	"fmt"

	"webtyp.com/update"
	"webtyp.com/update/keyless"
)

var (
	// ErrNoAsset: the Release lacks manifest.txt or manifest.sig.
	ErrNoAsset = errors.New("selfupdate: release has no asset")
	// ErrUnsigned: the Release has no keyless signature (checksums.txt.sigstore.json) and there is no update.pub to
	// accept a laptop-signed one (D41 migration) either.
	ErrUnsigned = errors.New("selfupdate: the release is not signed by the repository's release workflow")
	// ErrCheckerRepo: a Checker without Repo cannot tell whose release workflow must have signed.
	ErrCheckerRepo = errors.New("selfupdate: the checker needs the app repository (owner/repo)")
	// ErrVersionMismatch: the manifest was signed for another version than the Release tag.
	ErrVersionMismatch = errors.New("selfupdate: manifest version differs from the release tag")
)

// Update is a verified version ready to apply: its signed manifest and the
// compose file whose digest the manifest carries.
type Update struct {
	Manifest update.Manifest
	Compose  []byte

	imageFile string // the image that a publisher sent, already checked; "" = it is downloaded from the registry
}

// reference is the image as Docker names it on the server.
func (u Update) reference() string {
	if u.imageFile != "" {
		return sentReference(u.Manifest)
	}
	return u.Manifest.Reference()
}

// Checker finds a newer version that the app repository's release workflow signed keyless (D41): the bundle signs
// checksums.txt for update.ReleaseOf(Repo) at the release tag, and checksums.txt lists manifest.txt and compose.yaml.
// Example: m, ok, err := selfupdate.Checker{Releases: gh, Repo: "acme/shop"}.Check(state)
type Checker struct {
	Releases Releases
	Repo     string        // "owner/repo" whose release workflow signs the app's releases
	Verify   VerifyRelease // nil = keyless.Verify
	// PublicKey (update.pub) accepts a release signed on the developer's laptop (manifest.sig) while a server moves to
	// keyless releases (D41 migration, one version); nil = keyless only.
	PublicKey []byte
}

// Check returns the latest version when it is newer than the running one, was
// never marked as failed, and its manifest and compose file verify; ok is false when there is
// nothing to install. With no running version (first install) any release is newer.
func (c Checker) Check(s State) (u Update, ok bool, err error) {
	r, err := c.Releases.Latest()
	if err != nil {
		return Update{}, false, err
	}
	newer := s.Version == "" || update.IsOutdated(s.Version, r.Tag)
	if !newer || s.HasFailed(r.Tag) {
		return Update{}, false, nil
	}
	m, err := c.manifest(r)
	if err != nil {
		return Update{}, false, err
	}
	if m.Version != r.Tag {
		return Update{}, false, fmt.Errorf("%w: manifest %s, tag %s", ErrVersionMismatch, m.Version, r.Tag)
	}
	compose, err := c.asset(r, update.ComposeAsset)
	if err != nil {
		return Update{}, false, err
	}
	if err := m.CheckCompose(compose); err != nil {
		return Update{}, false, err
	}
	return Update{Manifest: m, Compose: compose}, true, nil
}

// manifest returns r's manifest only after its signature verifies: keyless when r carries the bundle, otherwise
// update.pub (migration). The manifest's compose digest then covers compose.yaml.
func (c Checker) manifest(r Release) (update.Manifest, error) {
	if !c.has(r, update.ChecksumsBundleAsset) {
		if c.PublicKey == nil {
			return update.Manifest{}, fmt.Errorf("%w: %s", ErrUnsigned, r.Tag)
		}
		text, err := c.asset(r, update.ManifestAsset)
		if err != nil {
			return update.Manifest{}, err
		}
		sig, err := c.asset(r, update.SignatureAsset)
		if err != nil {
			return update.Manifest{}, err
		}
		return update.VerifyManifest(text, sig, c.PublicKey)
	}
	if !validRepo(c.Repo) {
		return update.Manifest{}, ErrCheckerRepo
	}
	verify := c.Verify
	if verify == nil {
		verify = keyless.Verify
	}
	sums, err := c.asset(r, update.ChecksumsAsset)
	if err != nil {
		return update.Manifest{}, err
	}
	bundle, err := c.asset(r, update.ChecksumsBundleAsset)
	if err != nil {
		return update.Manifest{}, err
	}
	if err := verify(sums, bundle, update.ReleaseOf(c.Repo), r.Tag); err != nil {
		return update.Manifest{}, err
	}
	text, err := c.asset(r, update.ManifestAsset)
	if err != nil {
		return update.Manifest{}, err
	}
	return update.ManifestOfChecksums(text, sums)
}

func (c Checker) has(r Release, name string) bool {
	for _, a := range r.Assets {
		if a.Name == name {
			return true
		}
	}
	return false
}

func (c Checker) asset(r Release, name string) ([]byte, error) {
	for _, a := range r.Assets {
		if a.Name == name {
			return c.Releases.Download(a)
		}
	}
	return nil, fmt.Errorf("%w %s: %s", ErrNoAsset, r.Tag, name)
}
