package tests

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"webtyp.com/selfupdate"
	"webtyp.com/update"
)

const appRepo = "acme/shop"

// keylessRelease is an app release as its release workflow publishes it (D41): manifest.txt and compose.yaml listed in
// checksums.txt, and bundle standing for the Sigstore signature of checksums.txt.
func keylessRelease(t *testing.T, tag, bundle string) fakeReleases {
	t.Helper()
	compose, err := selfupdate.ComposeFile(selfupdate.App{Name: "acme-shop", Domain: "app.example.com", Repo: appRepo})
	if err != nil {
		t.Fatal(err)
	}
	text, err := update.EncodeManifest(update.Manifest{Version: tag, Image: testImage, Digest: testDigest, ComposeDigest: update.Digest(compose)})
	if err != nil {
		t.Fatal(err)
	}
	sums := fmt.Sprintf("%s  %s\n%s  %s\n", update.Digest(compose)[len("sha256:"):], update.ComposeAsset, update.Digest(text)[len("sha256:"):], update.ManifestAsset)
	return fakeReleases{tag: tag, assets: map[string][]byte{
		update.ManifestAsset:        text,
		update.ComposeAsset:         compose,
		update.ChecksumsAsset:       []byte(sums),
		update.ChecksumsBundleAsset: []byte(bundle),
	}}
}

// signedByApp accepts the bundle "app-signed" only from appRepo's release workflow at v1.0.0; the supervisor's
// release goes on to signedBy.
func signedByApp(sums, bundle []byte, w update.Workflow, tag string) error {
	if w == update.ReleaseOf(selfupdate.SupervisorRepo) {
		return signedBy(sums, bundle, w, tag)
	}
	if string(bundle) != "app-signed" || w != update.ReleaseOf(appRepo) || tag != "v1.0.0" {
		return errors.New("signature rejected")
	}
	return nil
}

func TestCheck_KeylessReleaseOfTheAppWorkflow(t *testing.T) {
	checker := selfupdate.Checker{Releases: keylessRelease(t, "v1.0.0", "app-signed"), Repo: appRepo, Verify: signedByApp}
	u, ok, err := checker.Check(selfupdate.State{Version: "v0.9.0"})
	if err != nil || !ok || u.Manifest.Version != "v1.0.0" {
		t.Fatalf("got %v %v %v", u.Manifest, ok, err)
	}
}

// D41: only what the app repository's release workflow signed for that tag is installed; no update.pub is needed,
// and without one a release that is not signed keyless is refused.
func TestCheck_KeylessRefuses(t *testing.T) {
	tamperedManifest := keylessRelease(t, "v1.0.0", "app-signed")
	tamperedManifest.assets[update.ManifestAsset] = []byte("version v1.0.0\n")
	tamperedCompose := keylessRelease(t, "v1.0.0", "app-signed")
	tamperedCompose.assets[update.ComposeAsset] = []byte("name: evil\n")
	laptopSigned := keylessRelease(t, "v1.0.0", "")
	delete(laptopSigned.assets, update.ChecksumsBundleAsset)
	cases := map[string]selfupdate.Checker{
		"forged signature":        {Releases: keylessRelease(t, "v1.0.0", "forged"), Repo: appRepo, Verify: signedByApp},
		"another repo signed it":  {Releases: keylessRelease(t, "v1.0.0", "app-signed"), Repo: "evil/shop", Verify: signedByApp},
		"manifest not in sums":    {Releases: tamperedManifest, Repo: appRepo, Verify: signedByApp},
		"compose not the signed":  {Releases: tamperedCompose, Repo: appRepo, Verify: signedByApp},
		"no repo":                 {Releases: keylessRelease(t, "v1.0.0", "app-signed"), Verify: signedByApp},
		"unsigned, no update.pub": {Releases: laptopSigned, Repo: appRepo, Verify: signedByApp},
	}
	for name, c := range cases {
		if _, ok, err := c.Check(selfupdate.State{Version: "v0.9.0"}); err == nil || ok {
			t.Errorf("%s: accepted (ok=%v)", name, ok)
		}
	}
	if _, _, err := cases["unsigned, no update.pub"].Check(selfupdate.State{}); !errors.Is(err, selfupdate.ErrUnsigned) {
		t.Errorf("got %v, want ErrUnsigned", err)
	}
}

// D41 end state: a server installed from a keyless release keeps no update.pub, and one left by an earlier install
// is removed when the install no longer passes it.
func TestInstall_KeylessReleaseLeavesNoPublicKey(t *testing.T) {
	root := t.TempDir()
	appDir := filepath.Join(root, "acme-shop")
	os.MkdirAll(appDir, 0o755)
	os.WriteFile(filepath.Join(appDir, selfupdate.FilePublicKey), []byte("old"), 0o644)
	cfg := selfupdate.InstallConfig{
		Repo: appRepo, Root: root,
		GitHubToken: "gh-secret", TunnelToken: "tun-secret", DNSToken: "dns-secret",
		Releases:           keylessRelease(t, "v1.0.0", "app-signed"),
		SupervisorReleases: supervisorRelease(supervisorRef, "signed"),
		VerifyRelease:      signedByApp,
		Engine:             func(string) selfupdate.Engine { return &fakeEngine{healthy: true} },
		Up:                 func(string, ...string) error { return nil },
		Chown:              func(string, int, int) error { return nil },
		Wait:               5 * time.Second, Every: time.Second, Sleep: func(time.Duration) {},
		CheckSudoers: func(string) error { return nil },
		CheckBinary:  func(string) error { return nil },
		SudoersDir:   t.TempDir(),
	}
	st, err := selfupdate.Install(cfg)
	if err != nil || st.Version != "v1.0.0" {
		t.Fatalf("got %v %v", st.Version, err)
	}
	if _, err := os.Stat(filepath.Join(appDir, selfupdate.FilePublicKey)); !os.IsNotExist(err) {
		t.Fatalf("update.pub must be gone after a keyless install: %v", err)
	}
}
