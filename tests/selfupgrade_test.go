package tests

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"webtyp.com/selfupdate"
	"webtyp.com/update"
)

// releasesOf serves latest as the newest selfupdate release, with a binary whose checksum is signed (verifyErr nil).
func releasesOf(latest string, binary []byte, verifyErr error) update.ReleaseSource {
	asset := update.AssetName("selfupdate", update.Target{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH})
	sum := sha256.Sum256(binary)
	base := "https://github.com/webtyp/selfupdate/releases/download/" + latest + "/"
	files := map[string][]byte{
		"https://api.github.com/repos/webtyp/selfupdate/releases/latest": []byte(`{"tag_name":"` + latest + `"}`),
		base + asset:                       binary,
		base + update.ChecksumsAsset:       []byte(hex.EncodeToString(sum[:]) + "  " + asset + "\n"),
		base + update.ChecksumsBundleAsset: []byte("bundle"),
	}
	return update.ReleaseSource{
		URL: "https://github.com/webtyp/selfupdate",
		Download: func(url string) ([]byte, error) {
			if b, ok := files[url]; ok {
				return b, nil
			}
			return nil, errors.New("404 " + url)
		},
		Verify: func([]byte, []byte, string) error { return verifyErr },
	}
}

func installedBinary(t *testing.T) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "selfupdate")
	if err := os.WriteFile(exe, []byte("v1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func rootOnly(string) error { return nil }

// D40: a newer signed release replaces the running binary, which runs again with the same arguments.
func TestUpdateSelf_NewerSignedReleaseReplacesAndRelaunches(t *testing.T) {
	exe := installedBinary(t)
	relaunched := ""
	err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{
		Version: "v1.0.0", Exe: exe, Source: releasesOf("v1.1.0", []byte("v1.1.0"), nil), CheckBinary: rootOnly,
		Relaunch: func(path string) error { relaunched = path; return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(exe); string(got) != "v1.1.0" || relaunched != exe {
		t.Fatalf("binary = %q, relaunched %q", got, relaunched)
	}
}

// S3: the same or an older release, or a dev build, never replaces anything.
func TestUpdateSelf_NeverGoesBack(t *testing.T) {
	for _, c := range []struct{ running, latest string }{{"v1.1.0", "v1.1.0"}, {"v1.2.0", "v1.1.0"}, {"dev", "v9.0.0"}} {
		exe := installedBinary(t)
		err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{
			Version: c.running, Exe: exe, Source: releasesOf(c.latest, []byte("other"), nil), CheckBinary: rootOnly,
			Relaunch: func(string) error { t.Fatalf("%s → %s relaunched", c.running, c.latest); return nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(exe); string(got) != "v1.0.0" {
			t.Fatalf("%s → %s: binary replaced", c.running, c.latest)
		}
	}
}

// S1 and signature: a binary someone else can write, or an unsigned release, leave everything as it was; a new
// binary that does not start is rolled back.
func TestUpdateSelf_RefusesWritableUnsignedAndRollsBack(t *testing.T) {
	exe := installedBinary(t)
	err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{
		Version: "v1.0.0", Exe: exe, Source: releasesOf("v1.1.0", []byte("v1.1.0"), nil),
		CheckBinary: func(string) error { return selfupdate.ErrBinaryWritable },
	})
	if !errors.Is(err, selfupdate.ErrBinaryWritable) {
		t.Fatalf("writable: err = %v", err)
	}
	if err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{
		Version: "v1.0.0", Exe: exe, Source: releasesOf("v1.1.0", []byte("v1.1.0"), errors.New("not signed")), CheckBinary: rootOnly,
	}); err == nil {
		t.Fatal("unsigned release installed")
	}
	if got, _ := os.ReadFile(exe); string(got) != "v1.0.0" {
		t.Fatalf("binary = %q, want untouched", got)
	}
	err = selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{
		Version: "v1.0.0", Exe: exe, Source: releasesOf("v1.1.0", []byte("v1.1.0"), nil), CheckBinary: rootOnly,
		Relaunch: func(string) error { return errors.New("exec format error") },
	})
	if err == nil {
		t.Fatal("a binary that does not start was kept")
	}
	if got, _ := os.ReadFile(exe); string(got) != "v1.0.0" {
		t.Fatalf("after a failed start: binary = %q, want the old one back", got)
	}
}

// S1 on a real file: one owned by a normal user is refused.
func TestRootOnlyWritable_RefusesAUserFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root: every temp file belongs to root")
	}
	if err := selfupdate.RootOnlyWritable(installedBinary(t)); !errors.Is(err, selfupdate.ErrBinaryWritable) {
		t.Fatalf("err = %v, want ErrBinaryWritable", err)
	}
}
