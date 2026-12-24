package selfupdate

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// BackupInterval is the time between daily database copies in serve mode.
const BackupInterval = 24 * time.Hour

// OpenSupervisor loads update.pub (if an earlier install left one: D41 migration), secrets/github_token and secrets/supervisor_token from dir
// and returns the configured Supervisor and its bearer token.
// Example: sup, token, err := selfupdate.OpenSupervisor(selfupdate.AppDir("shop"), "acme/shop", nil, nil)
func OpenSupervisor(dir, repo string, rel Releases, eng Engine) (*Supervisor, Tokens, error) {
	if !validRepo(repo) {
		return nil, Tokens{}, ErrAppRepo
	}
	var pub []byte // D41 migration: update.pub only on a server installed before keyless releases
	if pubRaw, err := os.ReadFile(filepath.Join(dir, FilePublicKey)); err == nil {
		if pub, err = DecodePublicKey(pubRaw); err != nil {
			return nil, Tokens{}, err
		}
	} else if !os.IsNotExist(err) {
		return nil, Tokens{}, err
	}
	ghBytes, err := os.ReadFile(filepath.Join(dir, DirSecrets, SecretGitHubToken))
	if err != nil || strings.TrimSpace(string(ghBytes)) == "" {
		return nil, Tokens{}, ErrNoGitHubToken
	}
	supBytes, err := os.ReadFile(filepath.Join(dir, DirSecrets, SecretSupervisorToken))
	if err != nil || strings.TrimSpace(string(supBytes)) == "" {
		return nil, Tokens{}, ErrNoSupervisorToken
	}
	ghToken := strings.TrimSpace(string(ghBytes))
	tokens := Tokens{App: strings.TrimSpace(string(supBytes))}
	// A server installed before S4 has no restore token yet: /restore stays
	// closed until the next install writes one.
	if b, err := os.ReadFile(filepath.Join(dir, DirSecrets, SecretRestoreToken)); err == nil {
		tokens.Restore = strings.TrimSpace(string(b))
	}

	if rel == nil {
		rel = GitHub{Repo: repo, Token: ghToken}
	}
	if eng == nil {
		eng = Compose{Dir: dir}
	}
	checker := Checker{Releases: rel, Repo: repo, PublicKey: pub}
	applier := Applier{Engine: eng, Dir: dir}
	return NewSupervisor(checker, applier, filepath.Join(dir, FileState)), tokens, nil
}

// RunBackupLoop calls s.Backup() on every tick of every (BackupInterval when <= 0) until ctx is done.
// Example: go selfupdate.RunBackupLoop(ctx, sup, selfupdate.BackupInterval)
func RunBackupLoop(ctx context.Context, s *Supervisor, every time.Duration) {
	if every <= 0 {
		every = BackupInterval
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.Backup()
		}
	}
}
