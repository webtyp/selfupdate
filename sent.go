package selfupdate

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"webtyp.com/crypto/asym"
	"webtyp.com/update"
)

// A version can reach the server in two ways: the server downloads what GitHub signed (Checker), or the computer of a
// person who publishes the app builds it and sends it through SSH (this file). What happens next is the same:
// Applier copies the database, migrates, switches and goes back when the new version does not answer.

// CommandReceive is the subcommand that installs a version sent through its standard input: `selfupdate receive <owner/repo>`.
const CommandReceive = "receive"

// askVersion, sent to CommandReceive in place of a version, asks which one the server runs. It travels by the command
// that the server already allows, so nobody has to prepare it again; a server with an older selfupdate refuses it as a
// version that is not valid and changes nothing.
const askVersion = "running version?\n"

const (
	// DirPublishers holds, for each app, the public keys whose versions the server installs. They are not secrets:
	// everyone on the server can read them and only root writes them.
	DirPublishers = "/etc/selfupdate/publishers"

	publishersMode    = 0o644
	publishersDirMode = 0o755

	sentImageAsset  = "image.tar.gz"
	sentFileMode    = 0o600
	maxSentText     = 1 << 20 // manifest and signature are small texts
	maxSentImage    = 2 << 30
	sentTempPattern = "incoming-*"

	// The two lists of images inside what `docker save` writes: which one `docker load` believes depends on how that
	// Docker stores images.
	dockerImagesList = "manifest.json"
	ociImagesList    = "index.json"
	ociImageName     = "io.containerd.image.name"
)

var (
	// ErrPublisher: the version is not signed by a computer this server lets publish.
	ErrPublisher = errors.New("selfupdate: this computer may not publish on the server: DEPLOY prepares it")
	// ErrSentVersion: what arrived is not one whole, well-formed version of this app.
	ErrSentVersion = errors.New("selfupdate: the version sent is not valid")
	// ErrNotInstalledYet: a version can only be sent to a server where the app was already installed.
	ErrNotInstalledYet = errors.New("selfupdate: the app is not installed on this server yet")
	// ErrServicesChanged: compose.yaml decides what each container may touch on the server, so it never comes from a
	// person's computer: only a release signed by GitHub changes it.
	ErrServicesChanged = errors.New("selfupdate: this version changes the services of the server (compose.yaml): publish it with the GitHub mode")
	// ErrNotNewer: the server already runs that version or a newer one.
	ErrNotNewer = errors.New("selfupdate: the server already runs this version or a newer one")
)

// ReceiveCommand is the exact command line the sudoers rule allows to send a version, e.g.
// "/usr/local/bin/selfupdate receive acme/shop".
func ReceiveCommand(repo string) string { return BinPath + " " + CommandReceive + " " + repo }

// ImageOf is the image name of the app of repo, the same whoever builds it.
// Example: selfupdate.ImageOf("Acme/shop") == "ghcr.io/acme/shop"
func ImageOf(repo string) string { return registryGHCR + repoSlash + strings.ToLower(repo) }

// EncodePublisher is the text of a public key in a publishers file and in the command that adds it: one word.
func EncodePublisher(publicKey []byte) (string, error) {
	if !isValidP256PublicKey(publicKey) {
		return "", ErrPublicKey
	}
	return base64.StdEncoding.EncodeToString(publicKey), nil
}

// validPublisher accepts only what EncodePublisher writes: it goes into a file of root and into a command line.
func validPublisher(key string) bool {
	der, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return false
	}
	again, err := EncodePublisher(der)
	return err == nil && again == key
}

func publishersFile(dir, repo string) string { return filepath.Join(dir, installRuleFile(repo)) }

// allowPublisher adds key (EncodePublisher) to the ones that may send versions of repo. Repeating it is safe.
func allowPublisher(dir, repo, key string) error {
	if !validPublisher(key) {
		return ErrPublisher
	}
	keys, err := publishersOf(dir, repo)
	if err != nil {
		return err
	}
	if slices.Contains(keys, key) {
		return nil
	}
	if err := os.MkdirAll(dir, publishersDirMode); err != nil {
		return err
	}
	path := publishersFile(dir, repo)
	tmp := path + tmpSuffix
	if err := os.WriteFile(tmp, []byte(strings.Join(append(keys, key), lineEnd)+lineEnd), publishersMode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, publishersMode); err != nil { // the umask of root may hide it from the check
		return err
	}
	return os.Rename(tmp, path)
}

func publishersOf(dir, repo string) ([]string, error) {
	data, err := os.ReadFile(publishersFile(dir, repo))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return strings.Fields(string(data)), err
}

// SentVersion is a version built on the computer that publishes it.
type SentVersion struct {
	Version string // the tag, e.g. "v1.2.0"
	Repo    string // "<owner>/<repo>"
	Compose []byte // ComposeFile: only its digest travels, the server must already have the same
	Image   []byte // `docker save <ImageOf(Repo)>:<Version>`, compressed with gzip
}

// Pack signs v with privateKey (P-256) and returns what `selfupdate receive` reads. The signature covers the version,
// the image and the digest of compose.yaml.
// Example: data, err := selfupdate.SentVersion{Version: "v1.2.0", Repo: "acme/shop", Compose: c, Image: i}.Pack(key)
func (v SentVersion) Pack(privateKey []byte) ([]byte, error) {
	text, signature, err := update.SignManifest(update.Manifest{
		Version:       v.Version,
		Image:         ImageOf(v.Repo),
		Digest:        update.Digest(v.Image),
		ComposeDigest: update.Digest(v.Compose),
	}, privateKey)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	w := tar.NewWriter(&out)
	for _, f := range []struct {
		name string
		data []byte
	}{{update.ManifestAsset, text}, {update.SignatureAsset, signature}, {sentImageAsset, v.Image}} {
		if err := w.WriteHeader(&tar.Header{Name: f.name, Mode: sentFileMode, Size: int64(len(f.data))}); err != nil {
			return nil, err
		}
		if _, err := w.Write(f.data); err != nil {
			return nil, err
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// ReceiveConfig configures Receive. Only Repo and Input are needed; the rest has the server's own values.
type ReceiveConfig struct {
	Repo          string
	Input         io.Reader // what SentVersion.Pack wrote
	Root          string    // "" = DirRoot
	DirPublishers string    // "" = DirPublishers
	Log           io.Writer // nil = io.Discard

	Engine func(dir string) Engine
	Up     func(dir string, services ...string) error
	Wait   time.Duration
	Every  time.Duration
	Now    func() time.Time
	Sleep  func(time.Duration)
}

// Receive installs the version that arrives through cfg.Input when a publisher of the app signed it and it is newer
// than the running one. It changes the image of the app and nothing else of the server. Nothing of what arrives is
// used, not even written to disk, before its signature is checked.
// When askVersion arrives instead, it only returns the running version.
// Example: state, err := selfupdate.Receive(selfupdate.ReceiveConfig{Repo: "acme/shop", Input: os.Stdin, Log: os.Stderr})
func Receive(cfg ReceiveConfig) (State, error) {
	if !validRepo(cfg.Repo) {
		return State{}, ErrAppRepo
	}
	logOut := cfg.Log
	if logOut == nil {
		logOut = io.Discard
	}
	dirPublishers := cfg.DirPublishers
	if dirPublishers == "" {
		dirPublishers = DirPublishers
	}
	keys, err := publishersOf(dirPublishers, cfg.Repo)
	if err != nil {
		return State{}, err
	}
	dir := ExistingAppDir(cfg.Root, cfg.Repo)
	if dir == "" {
		return State{}, ErrNotInstalledYet
	}

	input := bufio.NewReader(cfg.Input)
	if asked, _ := input.Peek(len(askVersion)); string(asked) == askVersion {
		return LoadState(filepath.Join(dir, FileState))
	}
	in := tar.NewReader(input)
	m, err := readSentManifest(in, keys, cfg.Repo)
	if err != nil {
		return State{}, err
	}
	fmt.Fprintf(logOut, "version signed by a publisher: %s%s", m.Version, lineEnd)

	unlock, err := lockFile(filepath.Join(dir, fileApplyLock))
	if err != nil {
		return State{}, err
	}
	defer unlock()
	running, err := LoadState(filepath.Join(dir, FileState))
	if err != nil {
		return State{}, err
	}
	switch version := m.Version; {
	case running.Version == "":
		return State{}, ErrNotInstalledYet
	case running.HasFailed(version):
		return running, fmt.Errorf("%w: %s", ErrFailedBefore, version)
	case !update.IsOutdated(running.Version, version):
		return running, fmt.Errorf("%w: %s", ErrNotNewer, running.Version)
	}
	installed, err := os.ReadFile(filepath.Join(dir, FileCompose))
	if err != nil {
		return running, err
	}
	if m.CheckCompose(installed) != nil {
		return running, ErrServicesChanged
	}

	imageFile, err := readSentImage(in, dir, m)
	if err != nil {
		return running, err
	}
	defer os.Remove(imageFile)
	fmt.Fprintf(logOut, "image complete%s", lineEnd)
	u := Update{Manifest: m, Compose: installed, imageFile: imageFile}

	applier := Applier{Engine: Compose{Dir: dir, FromHost: true}, Dir: dir, Wait: cfg.Wait, Every: cfg.Every, Now: cfg.Now, Sleep: cfg.Sleep}
	if cfg.Engine != nil {
		applier.Engine = cfg.Engine(dir)
	}
	up := cfg.Up
	if up == nil {
		up = defaultUp
	}
	return updateInstalled(applier, running, u, func() error { return up(dir) }, logOut)
}

// readSentManifest reads the manifest and its signature, in that order, and checks that they are for repo.
func readSentManifest(in *tar.Reader, keys []string, repo string) (update.Manifest, error) {
	var texts [2][]byte
	for i, name := range []string{update.ManifestAsset, update.SignatureAsset} {
		h, err := in.Next()
		if err != nil || h.Name != name || h.Size > maxSentText {
			return update.Manifest{}, fmt.Errorf("%w: %s", ErrSentVersion, name)
		}
		if texts[i], err = io.ReadAll(in); err != nil {
			return update.Manifest{}, fmt.Errorf("%w: %s: %v", ErrSentVersion, name, err)
		}
	}
	m, err := verifyPublisher(texts[0], texts[1], keys)
	if err != nil {
		return update.Manifest{}, err
	}
	if m.Image != ImageOf(repo) {
		return update.Manifest{}, fmt.Errorf("%w: it is of %s", ErrSentVersion, m.Image)
	}
	return m, nil
}

func verifyPublisher(text, signature []byte, keys []string) (update.Manifest, error) {
	for _, key := range keys {
		pub, err := DecodePublicKey([]byte(key))
		if err != nil {
			return update.Manifest{}, err
		}
		if ok, err := asym.Verify(text, signature, pub); err == nil && ok {
			return update.VerifyManifest(text, signature, pub)
		}
	}
	return update.Manifest{}, ErrPublisher
}

// readSentImage saves the image in the app's folder and returns its path once it is exactly the signed one and holds
// only the image of that version: loading it can never replace another image of the server.
func readSentImage(in *tar.Reader, dir string, m update.Manifest) (path string, err error) {
	h, err := in.Next()
	if err != nil || h.Name != sentImageAsset || h.Size > maxSentImage {
		return "", fmt.Errorf("%w: %s", ErrSentVersion, sentImageAsset)
	}
	f, err := os.CreateTemp(dir, sentTempPattern)
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	sum := sha256.New()
	if _, err := io.Copy(io.MultiWriter(f, sum), in); err != nil {
		return "", fmt.Errorf("%w: %s: %v", ErrSentVersion, sentImageAsset, err)
	}
	if digestPrefix+hex.EncodeToString(sum.Sum(nil)) != m.Digest {
		return "", fmt.Errorf("%w: the image is not the signed one", ErrSentVersion)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	names, err := namesOfImages(f)
	if err != nil {
		return "", err
	}
	want := sentReference(m)
	for _, name := range names {
		if name != want {
			return "", fmt.Errorf("%w: it also holds %s", ErrSentVersion, name)
		}
	}
	if len(names) == 0 {
		return "", fmt.Errorf("%w: it does not hold %s", ErrSentVersion, want)
	}
	return f.Name(), nil
}

const digestPrefix = "sha256:"

// sentReference names an image that was sent: there is no registry to pin it to, the signature already did.
func sentReference(m update.Manifest) string { return m.Image + ":" + m.Version }

// namesOfImages lists every image name inside what `docker save | gzip` wrote.
func namesOfImages(r io.Reader) ([]string, error) {
	plain, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSentVersion, err)
	}
	var names []string
	files := tar.NewReader(plain)
	for {
		h, err := files.Next()
		if errors.Is(err, io.EOF) {
			return names, nil
		}
		if err != nil {
			return nil, fmt.Errorf("%w: %v", ErrSentVersion, err)
		}
		list := json.NewDecoder(io.LimitReader(files, maxSentText))
		switch filepath.Clean(h.Name) {
		case dockerImagesList:
			var images []struct{ RepoTags []string }
			if err := list.Decode(&images); err != nil {
				return nil, fmt.Errorf("%w: %s: %v", ErrSentVersion, h.Name, err)
			}
			for _, i := range images {
				names = append(names, i.RepoTags...)
			}
		case ociImagesList:
			var index struct {
				Manifests []struct{ Annotations map[string]string }
			}
			if err := list.Decode(&index); err != nil {
				return nil, fmt.Errorf("%w: %s: %v", ErrSentVersion, h.Name, err)
			}
			for _, m := range index.Manifests {
				names = append(names, m.Annotations[ociImageName])
			}
		}
	}
}
