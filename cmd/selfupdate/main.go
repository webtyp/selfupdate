package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/term"
	"webtyp.com/selfupdate"
)

// Version is set by the release build (-X main.Version=<tag>); "dev" never updates itself.
var Version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}
	switch os.Args[1] {
	case "serve":
		if len(os.Args) != 4 {
			usage()
			os.Exit(1)
		}
		repo, app := os.Args[2], os.Args[3]
		sup, tokens, err := selfupdate.OpenSupervisor(selfupdate.AppDir(app), repo, nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		go selfupdate.RunBackupLoop(context.Background(), sup, selfupdate.BackupInterval)
		if err := http.ListenAndServe(":"+selfupdate.SupervisorPort, sup.Handler(tokens)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "install":
		if len(os.Args) != 3 {
			usage()
			os.Exit(1)
		}
		// D40: first become the latest signed selfupdate (relaunches with the same arguments when it changes).
		if err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{Version: Version, Log: os.Stderr}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		repo := os.Args[2]
		appDir := selfupdate.ExistingAppDir(selfupdate.DirRoot, repo)
		existingFile := func(parts ...string) string {
			if appDir == "" {
				return ""
			}
			return filepath.Join(append([]string{appDir}, parts...)...)
		}
		in := bufio.NewReader(os.Stdin)
		cfg := selfupdate.InstallConfig{
			Repo:            repo,
			PublicKey:       existingPublicKey(existingFile(selfupdate.FilePublicKey)),
			GitHubToken:     envOrPrompt(in, "GITHUB_TOKEN", existingFile(selfupdate.DirSecrets, selfupdate.SecretGitHubToken), "GitHub read token: ", true, false),
			TunnelToken:     envOrPrompt(in, "TUNNEL_TOKEN", existingFile(selfupdate.DirSecrets, selfupdate.SecretTunnelToken), "Cloudflare Tunnel token: ", true, false),
			DNSToken:        envOrPrompt(in, "DNS_TOKEN", existingFile(selfupdate.DirSecrets, selfupdate.SecretDNSToken), "Cloudflare DNS API token: ", true, false),
			LANAddress:      os.Getenv(selfupdate.EnvLANAddress),
			SupervisorImage: os.Getenv(selfupdate.EnvSupervisorImage),
			Log:             os.Stderr,
			SudoUser:        os.Getenv("SUDO_USER"),
		}
		st, err := selfupdate.Install(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(st.Version)
	case "host":
		if err := selfupdate.UpdateSelf(selfupdate.SelfUpdateConfig{Version: Version, Log: os.Stderr}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cfg := selfupdate.HostConfig{
			Hostname:         os.Getenv("HOST_NAME"),
			TailscaleAuthKey: os.Getenv("TAILSCALE_AUTH_KEY"),
			TunnelToken:      os.Getenv("TUNNEL_TOKEN"),
			AllowLANHTTPS:    os.Getenv("ALLOW_LAN_HTTPS") == "1",
			SkipAptUpgrade:   os.Getenv("SKIP_APT_UPGRADE") == "1",
			Log:              os.Stderr,
		}
		if err := selfupdate.ProvisionHost(cfg); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "proxy":
		if len(os.Args) != 4 {
			usage()
			os.Exit(1)
		}
		if err := runProxy(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "restore":
		if len(os.Args) != 4 {
			usage()
			os.Exit(1)
		}
		if err := runRestore(os.Args[2], os.Args[3]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(1)
	}
}

// existingPublicKey is the update.pub an earlier install left (D41 migration: it still accepts laptop-signed releases
// for one version); "" when there is none. Never asked for: new releases are signed keyless by the app's workflow.
func existingPublicKey(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(b)
}

func envOrPrompt(in *bufio.Reader, key, existingPath, prompt string, secret, binaryBase64 bool) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	if existingPath != "" {
		if b, err := os.ReadFile(existingPath); err == nil && len(bytes.TrimSpace(b)) > 0 {
			if binaryBase64 {
				return base64.StdEncoding.EncodeToString(b)
			}
			return strings.TrimSpace(string(b))
		}
	}
	fmt.Fprint(os.Stderr, prompt)
	if secret && term.IsTerminal(int(os.Stdin.Fd())) {
		b, _ := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		return strings.TrimSpace(string(b))
	}
	line, _ := in.ReadString('\n')
	return strings.TrimSpace(line)
}

func runRestore(app, file string) error {
	tokBytes, err := os.ReadFile(filepath.Join(selfupdate.AppDir(app), selfupdate.DirSecrets, selfupdate.SecretRestoreToken))
	if err != nil {
		return fmt.Errorf("%w (run selfupdate install once to create it)", err)
	}
	payload, err := json.Marshal(struct {
		File string `json:"file"`
	}{File: file})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+selfupdate.SupervisorPort+selfupdate.PathRestore, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(tokBytes)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var st selfupdate.Status
	_ = json.NewDecoder(resp.Body).Decode(&st)
	fmt.Println(st.Phase)
	if resp.StatusCode >= http.StatusBadRequest {
		if st.Message != "" {
			return fmt.Errorf("%s", st.Message)
		}
		return fmt.Errorf("restore failed with HTTP %d", resp.StatusCode)
	}
	return nil
}

func runProxy(listenAddr, routesPath string) error {
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return err
	}
	defer ln.Close()
	p := &selfupdate.SNIProxy{RoutesPath: routesPath}
	return p.Serve(ln)
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage:\n  selfupdate host\n  selfupdate install <owner/repo>\n  selfupdate serve <owner/repo> <app>\n  selfupdate proxy <listen-addr> <routes.json>\n  selfupdate restore <app> <file>")
}
