package tests

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"io"
	"math/big"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"webtyp.com/selfupdate"
)

func TestSNIProxyRoutesTwoTLSAppsWithoutTerminatingTLS(t *testing.T) {
	alphaAddr, alphaCert := startTLSBackend(t, "alpha.example.com", "hello-alpha")
	betaAddr, betaCert := startTLSBackend(t, "beta.example.com", "hello-beta")

	routesPath := filepath.Join(t.TempDir(), selfupdate.FileHostRoutes)
	if err := selfupdate.RegisterHostRoute(routesPath, "alpha.example.com", alphaAddr); err != nil {
		t.Fatal(err)
	}
	if err := selfupdate.RegisterHostRoute(routesPath, "beta.example.com", betaAddr); err != nil {
		t.Fatal(err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	proxy := &selfupdate.SNIProxy{RoutesPath: routesPath}
	go proxy.Serve(ln)

	for _, tc := range []struct {
		host string
		cert *x509.Certificate
		want string
	}{
		{"alpha.example.com", alphaCert, "hello-alpha"},
		{"beta.example.com", betaCert, "hello-beta"},
	} {
		pool := x509.NewCertPool()
		pool.AddCert(tc.cert)
		client := &http.Client{
			Transport: &http.Transport{
				TLSClientConfig: &tls.Config{
					ServerName: tc.host,
					RootCAs:    pool,
				},
				DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
			},
			Timeout: 5 * time.Second,
		}
		req, _ := http.NewRequest(http.MethodGet, "https://"+ln.Addr().String()+"/", nil)
		req.Host = tc.host
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s via SNIProxy: %v", tc.host, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.TrimSpace(string(body)) != tc.want {
			t.Fatalf("%s: got %q, want %q", tc.host, string(body), tc.want)
		}
	}
}

func startTLSBackend(t *testing.T, dnsName, reply string) (string, *x509.Certificate) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: dnsName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{dnsName},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	tlsCfg := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", tlsCfg)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, reply)
		}),
	}
	go srv.Serve(ln)
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().String(), cert
}
