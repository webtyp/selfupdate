package selfupdate

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// CommandProxy is the subcommand that runs the LAN :443 SNI passthrough router (D9).
	CommandProxy = "proxy"
	// FileHostRoutes holds the domain -> backend host:port map read by SNIProxy.
	FileHostRoutes = "routes.json"

	sniPeekTimeout = 5 * time.Second
	sniDialTimeout = 5 * time.Second
	sniMaxHello    = 16 * 1024
)

var (
	// ErrNoSNI is returned when a TLS ClientHello carries no Server Name Indication.
	ErrNoSNI = errors.New("selfupdate: TLS ClientHello has no SNI server name")
	// ErrUnknownSNI is returned when no backend route matches the requested SNI hostname.
	ErrUnknownSNI = errors.New("selfupdate: no route registered for SNI hostname")
)

// LoadHostRoutes reads domain -> backend (host:port) mappings from path.
// A missing file returns an empty map with nil error.
func LoadHostRoutes(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	routes := map[string]string{}
	if len(bytes.TrimSpace(b)) == 0 {
		return routes, nil
	}
	if err := json.Unmarshal(b, &routes); err != nil {
		return nil, err
	}
	return routes, nil
}

// RegisterHostRoute atomically records domain -> backend in path (e.g. /opt/host/routes.json).
func RegisterHostRoute(path, domain, backend string) error {
	routes, err := LoadHostRoutes(path)
	if err != nil {
		return err
	}
	routes[strings.ToLower(strings.TrimSpace(domain))] = strings.TrimSpace(backend)
	data, err := json.MarshalIndent(routes, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// PeekClientHelloSNI reads the TLS ClientHello from r without terminating TLS,
// returning the requested ServerName and the exact bytes read so the caller can
// replay them to the upstream backend.
func PeekClientHelloSNI(r io.Reader) (string, []byte, error) {
	var buf bytes.Buffer
	tee := io.TeeReader(io.LimitReader(r, sniMaxHello), &buf)

	var serverName string
	errAbort := errors.New("sni-captured")
	tlsConn := tls.Server(&readOnlyConn{reader: tee}, &tls.Config{
		GetConfigForClient: func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			serverName = strings.ToLower(strings.TrimSpace(hello.ServerName))
			return nil, errAbort
		},
	})
	_ = tlsConn.Handshake()
	if serverName == "" {
		return "", buf.Bytes(), ErrNoSNI
	}
	return serverName, buf.Bytes(), nil
}

// SNIProxy routes incoming TLS connections on a single port (e.g. :443) to per-app
// backends by peeking TLS SNI without terminating TLS (each app owns its own cert, D9).
type SNIProxy struct {
	RoutesPath string
	Lookup     func(domain string) (string, bool)
	Dial       func(network, addr string) (net.Conn, error)
}

// Serve accepts connections on ln until ln is closed.
func (p *SNIProxy) Serve(ln net.Listener) error {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return err
		}
		go p.handle(conn)
	}
}

func (p *SNIProxy) handle(client net.Conn) {
	defer client.Close()
	_ = client.SetReadDeadline(time.Now().Add(sniPeekTimeout))
	sni, hello, err := PeekClientHelloSNI(client)
	if err != nil {
		return
	}
	_ = client.SetReadDeadline(time.Time{})

	backendAddr, ok := p.resolve(sni)
	if !ok {
		return
	}
	dial := p.Dial
	if dial == nil {
		dial = func(network, addr string) (net.Conn, error) {
			return net.DialTimeout(network, addr, sniDialTimeout)
		}
	}
	upstream, err := dial("tcp", backendAddr)
	if err != nil {
		return
	}
	defer upstream.Close()

	if _, err := upstream.Write(hello); err != nil {
		return
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(upstream, client)
		if tc, ok := upstream.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, upstream)
		if tc, ok := client.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	wg.Wait()
}

func (p *SNIProxy) resolve(domain string) (string, bool) {
	if p.Lookup != nil {
		return p.Lookup(domain)
	}
	if p.RoutesPath == "" {
		return "", false
	}
	routes, err := LoadHostRoutes(p.RoutesPath)
	if err != nil {
		return "", false
	}
	addr, ok := routes[domain]
	return addr, ok && addr != ""
}

// readOnlyConn adapts an io.Reader to net.Conn for tls.Server ClientHello inspection.
type readOnlyConn struct{ reader io.Reader }

func (c *readOnlyConn) Read(p []byte) (int, error)         { return c.reader.Read(p) }
func (c *readOnlyConn) Write(p []byte) (int, error)        { return 0, io.ErrClosedPipe }
func (c *readOnlyConn) Close() error                       { return nil }
func (c *readOnlyConn) LocalAddr() net.Addr                { return nil }
func (c *readOnlyConn) RemoteAddr() net.Addr               { return nil }
func (c *readOnlyConn) SetDeadline(time.Time) error        { return nil }
func (c *readOnlyConn) SetReadDeadline(time.Time) error    { return nil }
func (c *readOnlyConn) SetWriteDeadline(time.Time) error   { return nil }
