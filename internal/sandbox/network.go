package sandbox

import (
	"bytes"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// setupNetwork decides how Network steps reach the internet.
func (e *engine) setupNetwork(network string) {
	loopback := false
	for _, k := range proxyVars[:3] {
		loopback = loopback || loopbackProxy(hostEnv(k))
	}
	// On Linux a proxy on this machine's loopback is reachable only from the
	// host's network. Elsewhere containers run in a VM, where the engine has a
	// name for the host.
	desktop := runtime.GOOS != "linux"
	if network == "" && loopback && !desktop {
		network = "host"
	}
	e.net = network
	for _, k := range proxyVars {
		v := hostEnv(k)
		if v == "" || strings.ContainsAny(v, "\r\n\x00") {
			continue
		}
		if desktop && k != "NO_PROXY" && loopbackProxy(v) {
			v = desktopProxy(v, e.podman)
		}
		e.proxy = append(e.proxy, k+"="+v, strings.ToLower(k)+"="+v)
	}
}

func hostEnv(k string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return os.Getenv(strings.ToLower(k))
}

func parseProxy(v string) *url.URL {
	if !strings.Contains(v, "://") {
		v = "http://" + v
	}
	u, err := url.Parse(v)
	if err != nil {
		return nil
	}
	return u
}

func loopbackProxy(v string) bool {
	u := parseProxy(v)
	if v == "" || u == nil {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	ip := net.ParseIP(h)
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}

func desktopProxy(v string, podman bool) string {
	u := parseProxy(v)
	host := "host.docker.internal"
	if podman {
		host = "host.containers.internal"
	}
	if p := u.Port(); p != "" {
		host += ":" + p
	}
	u.Host = host
	return u.String()
}

// caBundle writes the certificates that Network steps should trust to a file
// they can read, and returns its path. SSL_CERT_FILE replaces a tool's own
// list, so the system's certificates are part of it.
func caBundle(option string, logf func(string, ...any)) (string, error) {
	src := option
	for _, k := range []string{"SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS"} {
		if src == "" {
			src = os.Getenv(k)
		}
	}
	if src == "" {
		return "", nil
	}
	own, err := os.ReadFile(src)
	n := 0
	var out bytes.Buffer
	seen := map[[32]byte]bool{}
	add := func(b []byte) {
		for {
			var block *pem.Block
			if block, b = pem.Decode(b); block == nil {
				return
			}
			// Only certificates: the file may also hold a private key.
			sum := sha256.Sum256(block.Bytes)
			if block.Type != "CERTIFICATE" || seen[sum] {
				continue
			}
			if _, err := x509.ParseCertificate(block.Bytes); err != nil {
				continue
			}
			seen[sum] = true
			n++
			pem.Encode(&out, &pem.Block{Type: block.Type, Bytes: block.Bytes})
		}
	}
	add(own)
	if err == nil && n == 0 {
		err = fmt.Errorf("%s holds no PEM certificate", src)
	}
	if err != nil {
		if option == "" { // merely found in the environment
			logf("warning: ignoring CA certificates: %v", err)
			return "", nil
		}
		return "", fmt.Errorf("CA certificates: %w", err)
	}
	for _, f := range []string{"/etc/ssl/certs/ca-certificates.crt", "/etc/pki/tls/certs/ca-bundle.crt", "/etc/ssl/cert.pem", "/etc/ssl/ca-bundle.pem"} {
		if b, err := os.ReadFile(f); err == nil {
			add(b)
			break
		}
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no place for the CA certificates: %w", err)
	}
	dir = filepath.Join(dir, "whichver")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, fmt.Sprintf("ca-%x.pem", sha256.Sum256(out.Bytes())))
	if old, err := os.ReadFile(dst); err == nil && bytes.Equal(old, out.Bytes()) {
		return hostPath(dst)
	}
	tmp, err := os.CreateTemp(dir, "ca-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(out.Bytes())
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dst)
	}
	if err != nil {
		return "", fmt.Errorf("CA certificates: %w", err)
	}
	return hostPath(dst)
}

// clientAddsProxies reports whether docker's client configuration tells it to
// put proxy settings, maybe with a password, into every container.
func clientAddsProxies() bool {
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		dir = filepath.Join(home, ".docker")
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	return err == nil && bytes.Contains(b, []byte(`"proxies"`))
}
