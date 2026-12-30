package tests

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"webtyp.com/crypto/asym"
	"webtyp.com/selfupdate"
)

// publisher is a computer that sends versions of appRepo.
type publisher struct{ public, private []byte }

func newPublisher(t *testing.T) publisher {
	t.Helper()
	pub, priv, err := asym.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return publisher{pub, priv}
}

// savedImage is what `docker save | gzip` writes for an image known by names; listed only in the OCI list when other.
func savedImage(t *testing.T, name, other string) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	files := map[string]string{
		"manifest.json": `[{"RepoTags":["` + name + `"]}]`,
		"index.json":    `{"manifests":[{"annotations":{"io.containerd.image.name":"` + name + `"}}` + other + `]}`,
	}
	for _, f := range []string{"index.json", "manifest.json"} {
		if err := w.WriteHeader(&tar.Header{Name: f, Mode: 0o600, Size: int64(len(files[f]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(files[f])); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func (i installer) sent(version string) selfupdate.SentVersion {
	i.t.Helper()
	return selfupdate.SentVersion{
		Version: version, Repo: appRepo, Compose: []byte(i.read(selfupdate.FileCompose)),
		Image: savedImage(i.t, selfupdate.ImageOf(appRepo)+":"+version, ""),
	}
}

// receive installs v signed by from on a server that lets allowed publish.
func (i installer) receive(v selfupdate.SentVersion, from publisher, allowed ...publisher) (selfupdate.State, error) {
	i.t.Helper()
	data, err := v.Pack(from.private)
	if err != nil {
		i.t.Fatal(err)
	}
	return i.receiveBytes(data, allowed...)
}

func (i installer) receiveBytes(data []byte, allowed ...publisher) (selfupdate.State, error) {
	i.t.Helper()
	dir := i.t.TempDir()
	var keys []string
	for _, p := range allowed {
		key, err := selfupdate.EncodePublisher(p.public)
		if err != nil {
			i.t.Fatal(err)
		}
		keys = append(keys, key)
	}
	if err := os.WriteFile(filepath.Join(dir, "selfupdate-"+strings.ReplaceAll(appRepo, "/", "-")), []byte(strings.Join(keys, "\n")+"\n"), 0o644); err != nil {
		i.t.Fatal(err)
	}
	i.clk.Sleep(time.Minute)
	return selfupdate.Receive(selfupdate.ReceiveConfig{
		Repo: appRepo, Root: i.root, DirPublishers: dir, Input: bytes.NewReader(data),
		Engine: func(string) selfupdate.Engine { return i.eng },
		Up:     func(string, ...string) error { i.eng.calls = append(i.eng.calls, "up"); return nil },
		Wait:   3 * time.Second, Every: time.Second, Now: i.clk.Now, Sleep: i.clk.Sleep,
	})
}

// A version sent by a publisher is installed as one from GitHub: the database is copied before anything changes.
func TestReceive_InstallsWhatAPublisherSigned(t *testing.T) {
	i, laptop, other := newInstaller(t), newPublisher(t), newPublisher(t)
	v := i.sent("v1.1.0")
	st, err := i.receive(v, laptop, other, laptop)
	if err != nil || st.Version != "v1.1.0" || st.PreviousVersion != "v1.0.0" || st.Image != selfupdate.ImageOf(appRepo)+":v1.1.0" {
		t.Fatalf("receive: %+v, %v", st, err)
	}
	want := []string{"backup", "load", "migrate", "switch", "healthy", "up", "healthy"}
	if got := i.steps(); !slices.Equal(got, want) {
		t.Fatalf("steps = %q\nwant    %q", got, want)
	}
	if !bytes.Equal(i.eng.loadedImage, v.Image) {
		t.Fatal("the image Docker got is not the one that was sent")
	}
	if left, _ := filepath.Glob(filepath.Join(i.root, "acme-shop", "incoming-*")); len(left) != 0 {
		t.Fatalf("the image is left behind: %q", left)
	}
	if st, err := i.install("v1.2.0", ""); err != nil || st.Version != "v1.2.0" || st.PreviousVersion != "v1.1.0" {
		t.Fatalf("GitHub's next version over a sent one: %+v, %v", st, err)
	}
}

func TestReceive_VersionThatFailsIsTakenBackOnce(t *testing.T) {
	i, laptop := newInstaller(t), newPublisher(t)
	running := i.read(selfupdate.FileState)
	i.eng.healthy = false
	if st, err := i.receive(i.sent("v1.1.0"), laptop, laptop); !errors.Is(err, selfupdate.ErrUnhealthy) || st.Version != "v1.0.0" {
		t.Fatalf("receive: %+v, %v; want ErrUnhealthy and v1.0.0", st, err)
	}
	if last := i.eng.calls[slices.IndexFunc(i.eng.calls, func(c string) bool { return strings.HasPrefix(c, "switch") }):]; !strings.Contains(strings.Join(last[1:], "\n"), "switch ") {
		t.Fatalf("it never switched back: %q (it ran %s)", i.eng.calls, running)
	}
	i.eng.healthy = true
	if _, err := i.receive(i.sent("v1.1.0"), laptop, laptop); !errors.Is(err, selfupdate.ErrFailedBefore) {
		t.Fatalf("second try: %v, want ErrFailedBefore", err)
	}
}

// Asking which version runs needs no publisher and touches nothing.
func TestReceive_SaysWhichVersionRuns(t *testing.T) {
	i := newInstaller(t)
	i.eng.calls = nil
	st, err := i.receiveBytes([]byte("running version?\n"))
	if err != nil || st.Version != "v1.0.0" || len(i.eng.calls) != 0 {
		t.Fatalf("receive: %+v, %v; it ran %q", st, err, i.eng.calls)
	}
}

// Whatever is not a newer, whole version of this app, signed by a publisher and for the services the server already
// has, changes nothing.
func TestReceive_RefusesEverythingElse(t *testing.T) {
	i, laptop, stranger := newInstaller(t), newPublisher(t), newPublisher(t)
	image := selfupdate.ImageOf(appRepo) + ":v1.1.0"
	change := func(f func(*selfupdate.SentVersion)) selfupdate.SentVersion {
		v := i.sent("v1.1.0")
		f(&v)
		return v
	}
	pack := func(v selfupdate.SentVersion, p publisher) []byte {
		data, err := v.Pack(p.private)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	whole := pack(i.sent("v1.1.0"), laptop)
	altered := bytes.Clone(whole)
	altered[bytes.Index(altered, []byte{0x1f, 0x8b})+40] ^= 0xff // inside the image, after its signed manifest

	for name, c := range map[string]struct {
		data    []byte
		allowed []publisher
		want    error
	}{
		"nobody may publish":     {whole, nil, selfupdate.ErrPublisher},
		"another computer":       {pack(i.sent("v1.1.0"), stranger), []publisher{laptop}, selfupdate.ErrPublisher},
		"the running version":    {pack(i.sent("v1.0.0"), laptop), []publisher{laptop}, selfupdate.ErrNotNewer},
		"an older version":       {pack(i.sent("v0.9.0"), laptop), []publisher{laptop}, selfupdate.ErrNotNewer},
		"another app":            {pack(change(func(v *selfupdate.SentVersion) { v.Repo = "acme/other" }), laptop), []publisher{laptop}, selfupdate.ErrSentVersion},
		"other services":         {pack(change(func(v *selfupdate.SentVersion) { v.Compose = []byte("name: acme-shop\n") }), laptop), []publisher{laptop}, selfupdate.ErrServicesChanged},
		"an altered image":       {altered, []publisher{laptop}, selfupdate.ErrSentVersion},
		"a connection cut short": {whole[:len(whole)/2], []publisher{laptop}, selfupdate.ErrSentVersion},
		"nothing":                {nil, []publisher{laptop}, selfupdate.ErrSentVersion},
		"an image with another name": {pack(change(func(v *selfupdate.SentVersion) { v.Image = savedImage(t, "postgres:17", "") }), laptop),
			[]publisher{laptop}, selfupdate.ErrSentVersion},
		"a second image hidden in one list": {pack(change(func(v *selfupdate.SentVersion) {
			v.Image = savedImage(t, image, `,{"annotations":{"io.containerd.image.name":"postgres:17"}}`)
		}), laptop), []publisher{laptop}, selfupdate.ErrSentVersion},
	} {
		i.eng.calls = nil
		if _, err := i.receiveBytes(c.data, c.allowed...); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if len(i.eng.calls) != 0 {
			t.Errorf("%s: something ran on the server: %q", name, i.eng.calls)
		}
	}

	empty := installer{t: t, root: t.TempDir(), eng: &fakeEngine{}, clk: &clock{}}
	if _, err := empty.receiveBytes(whole, laptop); !errors.Is(err, selfupdate.ErrNotInstalledYet) {
		t.Errorf("a server without the app: %v", err)
	}
}
