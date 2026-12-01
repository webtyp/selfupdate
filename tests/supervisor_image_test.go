package tests

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"

	"webtyp.com/crypto/asym"
	"webtyp.com/selfupdate"
	"webtyp.com/update"
)

const supervisorTag = "v0.1.0"

var supervisorRef = selfupdate.SupervisorImageName + "@" + testDigest

// supervisorRelease is a supervisor release whose checksums list image.txt; bundle stands for its signature.
func supervisorRelease(image, bundle string) fakeReleases {
	sum := sha256.Sum256([]byte(image))
	return fakeReleases{tag: supervisorTag, assets: map[string][]byte{
		update.ImageAsset:           []byte(image),
		update.ChecksumsAsset:       fmt.Appendf(nil, "%s  %s\n", hex.EncodeToString(sum[:]), update.ImageAsset),
		update.ChecksumsBundleAsset: []byte(bundle),
	}}
}

// signedBy accepts only the bundle "signed" from SupervisorRepo's release workflow at supervisorTag.
func signedBy(sums, bundle []byte, w update.Workflow, tag string) error {
	if string(bundle) != "signed" || w != update.ReleaseOf(selfupdate.SupervisorRepo) || tag != supervisorTag {
		return errors.New("signature rejected")
	}
	return nil
}

func TestResolveSupervisorImage_SignedPinnedImage(t *testing.T) {
	got, err := selfupdate.ResolveSupervisorImage(supervisorRelease(supervisorRef+"\n", "signed"), signedBy)
	if err != nil || got != supervisorRef {
		t.Fatalf("got %q %v, want %q", got, err, supervisorRef)
	}
}

// The servers' supervisor runs only an image its release workflow signed, pinned by digest (audit: same scheme as A5).
func TestResolveSupervisorImage_Refuses(t *testing.T) {
	tampered := supervisorRelease(supervisorRef, "signed")
	tampered.assets[update.ImageAsset] = []byte(selfupdate.SupervisorImageName + "@sha256:" + "0000000000000000000000000000000000000000000000000000000000000000")
	missing := supervisorRelease(supervisorRef, "signed")
	delete(missing.assets, update.ChecksumsBundleAsset)
	cases := map[string]fakeReleases{
		"unsigned":              supervisorRelease(supervisorRef, "forged"),
		"image.txt not in sums": tampered,
		"moving tag":            supervisorRelease(selfupdate.SupervisorImageName+":latest", "signed"),
		"another image":         supervisorRelease("ghcr.io/evil/selfupdate@"+testDigest, "signed"),
		"no signature asset":    missing,
	}
	for name, rel := range cases {
		if got, err := selfupdate.ResolveSupervisorImage(rel, signedBy); err == nil {
			t.Errorf("%s: must be refused, got %q", name, got)
		}
	}
}

// Install resolves the supervisor before touching the disk: an unsigned supervisor leaves the server untouched.
func TestInstall_UnsignedSupervisorWritesNothing(t *testing.T) {
	pub, priv, _ := asym.GenerateKeyPair()
	root := t.TempDir()
	cfg := selfupdate.InstallConfig{
		Repo: "acme/shop", Root: root, PublicKey: base64.StdEncoding.EncodeToString(pub),
		GitHubToken: "gh", TunnelToken: "tun", DNSToken: "dns",
		Releases:           buildInstallRelease(t, pub, priv),
		SupervisorReleases: supervisorRelease(supervisorRef, "forged"),
		VerifyRelease:      signedBy,
	}
	if _, err := selfupdate.Install(cfg); err == nil {
		t.Fatal("an unsigned supervisor must fail the install")
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Fatalf("nothing may be written, found %d entries in %s", len(entries), root)
	}
}
