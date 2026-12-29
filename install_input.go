package selfupdate

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Keys of the lines an InstallInput travels in; a person can also give each as an environment variable.
const (
	InputGitHubToken = "GITHUB_TOKEN"
	InputTunnelToken = "TUNNEL_TOKEN"
	InputDNSToken    = "DNS_TOKEN"

	maxInputBytes = 64 << 10
)

// ErrInstallInput: a line handed to `selfupdate install` is not one of the known KEY=value lines, or a value has a
// line break. The message names the key, never the value.
var ErrInstallInput = errors.New("selfupdate: unreadable install input")

// InstallInput is what DEPLOY hands to `selfupdate install` on the server through the standard input of the SSH
// command: never as arguments (any user of the server lists them), files or logs. What is empty keeps the value the
// server already has.
// Example: ssh deploy@office sudo -n selfupdate install acme/shop < InstallInput{DNSToken: token}.Encode()
type InstallInput struct {
	GitHubToken string // reads the app's releases and image
	DNSToken    string // Cloudflare: the app's certificate
	TunnelToken string // Cloudflare Tunnel: only an app that is on the internet
	LANAddress  string // the server's address the app is published on, e.g. 192.168.1.10
}

func (i *InstallInput) fields() []struct {
	key   string
	value *string
} {
	return []struct {
		key   string
		value *string
	}{{InputGitHubToken, &i.GitHubToken}, {InputDNSToken, &i.DNSToken}, {InputTunnelToken, &i.TunnelToken}, {EnvLANAddress, &i.LANAddress}}
}

// Encode returns one KEY=value line for each value that is not empty.
func (i InstallInput) Encode() ([]byte, error) {
	var b strings.Builder
	for _, f := range i.fields() {
		v := strings.TrimSpace(*f.value)
		if v == "" {
			continue
		}
		if strings.ContainsAny(v, "\r\n") {
			return nil, fmt.Errorf("%w: %s has a line break", ErrInstallInput, f.key)
		}
		fmt.Fprintf(&b, "%s%s%s%s", f.key, envSeparator, v, lineEnd)
	}
	return []byte(b.String()), nil
}

// ReadInstallInput reads what Encode wrote, until r ends. No line at all is an empty input.
func ReadInstallInput(r io.Reader) (InstallInput, error) {
	var in InstallInput
	lines := bufio.NewScanner(io.LimitReader(r, maxInputBytes))
	for n := 1; lines.Scan(); n++ {
		line := strings.TrimSpace(lines.Text())
		if line == "" {
			continue
		}
		key, value, _ := strings.Cut(line, envSeparator)
		known := false
		for _, f := range in.fields() {
			if f.key == key {
				*f.value, known = strings.TrimSpace(value), true
			}
		}
		if !known { // the line is not quoted: it may be a bare token
			return InstallInput{}, fmt.Errorf("%w: line %d", ErrInstallInput, n)
		}
	}
	return in, lines.Err()
}
