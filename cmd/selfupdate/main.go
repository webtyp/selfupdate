package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"webtyp.com/selfupdate"
)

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
		sup, token, err := selfupdate.OpenSupervisor(selfupdate.AppDir(app), repo, nil, nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		go selfupdate.RunBackupLoop(context.Background(), sup, selfupdate.BackupInterval)
		if err := http.ListenAndServe(":"+selfupdate.SupervisorPort, sup.Handler(token)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "install":
		if len(os.Args) != 3 {
			usage()
			os.Exit(1)
		}
		in := bufio.NewReader(os.Stdin)
		cfg := selfupdate.InstallConfig{
			Repo:            os.Args[2],
			PublicKey:       envOrPrompt(in, "PUBLIC_KEY", "Publisher public key (update.pub, base64): "),
			GitHubToken:     envOrPrompt(in, "GITHUB_TOKEN", "GitHub read token: "),
			TunnelToken:     envOrPrompt(in, "TUNNEL_TOKEN", "Cloudflare Tunnel token: "),
			DNSToken:        envOrPrompt(in, "DNS_TOKEN", "Cloudflare DNS API token: "),
			LANAddress:      os.Getenv(selfupdate.EnvLANAddress),
			SupervisorImage: os.Getenv(selfupdate.EnvSupervisorImage),
		}
		st, err := selfupdate.Install(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(st.Version)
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

func envOrPrompt(in *bufio.Reader, key, prompt string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	fmt.Fprint(os.Stderr, prompt)
	line, _ := in.ReadString('\n')
	return strings.TrimSpace(line)
}

func runRestore(app, file string) error {
	tokBytes, err := os.ReadFile(filepath.Join(selfupdate.AppDir(app), selfupdate.DirSecrets, selfupdate.SecretSupervisorToken))
	if err != nil {
		return err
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

func usage() {
	fmt.Fprintln(os.Stderr, "Usage:\n  selfupdate install <owner/repo>\n  selfupdate serve <owner/repo> <app>\n  selfupdate restore <app> <file>")
}
