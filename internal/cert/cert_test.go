package cert

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/sites"
	"github.com/eeploi/eehelper/internal/vhost"
)

// server is a test system in its own folders: two site users, shop_example
// for shop.example and blog_example for blog.example, and nginx's folders
// with no ssl folder yet.
type server struct {
	t      *testing.T
	sys    cmdenv.System
	stdout strings.Builder
}

func newServer(t *testing.T) *server {
	t.Helper()
	base := t.TempDir()
	s := &server{t: t}
	s.sys = cmdenv.System{
		UID:    os.Geteuid(),
		Config: filepath.Join(base, "eehelper"),
		Nginx:  filepath.Join(base, "nginx"),
	}
	for _, dir := range []string{s.sys.Config, s.listDir(), s.sys.Nginx, s.available(), s.enabled()} {
		s.mkdir(dir)
	}
	for user, domain := range map[string]string{"shop_example": "shop.example", "blog_example": "blog.example"} {
		s.write(filepath.Join(s.listDir(), user), string(sites.Site{Domain: domain}.Format(user)), 0o644)
	}
	return s
}

func (s *server) listDir() string   { return filepath.Join(s.sys.Config, sites.Folder) }
func (s *server) available() string { return filepath.Join(s.sys.Nginx, nginx.Available) }
func (s *server) enabled() string   { return filepath.Join(s.sys.Nginx, nginx.Enabled) }
func (s *server) ssl() string       { return filepath.Join(s.sys.Nginx, nginx.SSL) }
func (s *server) key() string       { return filepath.Join(s.ssl(), "shop.example.key") }
func (s *server) crt() string       { return filepath.Join(s.ssl(), "shop.example.crt") }

func (s *server) mkdir(path string) {
	s.t.Helper()
	if err := os.Mkdir(path, 0o755); err != nil {
		s.t.Fatal(err)
	}
	s.chmod(path, 0o755)
}

func (s *server) write(path, text string, mode fs.FileMode) {
	s.t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		s.t.Fatal(err)
	}
	s.chmod(path, mode)
}

func (s *server) chmod(path string, mode fs.FileMode) {
	s.t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) symlink(target, path string) {
	s.t.Helper()
	if err := os.Symlink(target, path); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) env(stdin string) cmdenv.Env {
	return cmdenv.Env{Stdin: strings.NewReader(stdin), Stdout: &s.stdout, DeployUser: "deploy", System: s.sys}
}

// csr runs ssl-csr for shop.example and returns the request it printed.
func (s *server) csr() *x509.CertificateRequest {
	s.t.Helper()
	s.stdout.Reset()
	if err := CSR(s.env(""), "shop.example"); err != nil {
		s.t.Fatal(err)
	}
	out := s.stdout.String()
	block, rest := pem.Decode([]byte(out))
	if block == nil || block.Type != "CERTIFICATE REQUEST" || len(rest) != 0 || string(pem.EncodeToMemory(block)) != out {
		s.t.Fatalf("printed %q", out)
	}
	req, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		s.t.Fatal(err)
	}
	return req
}

// enable links shop.example's vhost, as vhost-enable does.
func (s *server) enable() {
	s.t.Helper()
	s.write(filepath.Join(s.available(), "shop.example"), "server {}\n", 0o644)
	s.symlink(nginx.VHost("shop.example"), filepath.Join(s.enabled(), "shop.example"))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// names lists a folder, so a test sees a temp file left behind.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, e := range entries {
		list = append(list, e.Name())
	}
	return list
}

// The test CA, made once.
var (
	caKey, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	caCert   = func() *x509.Certificate {
		tmpl := &x509.Certificate{
			SerialNumber:          big.NewInt(1),
			Subject:               pkix.Name{CommonName: "test CA"},
			NotBefore:             time.Now().Add(-time.Hour),
			NotAfter:              time.Now().Add(24 * time.Hour),
			IsCA:                  true,
			BasicConstraintsValid: true,
			KeyUsage:              x509.KeyUsageCertSign,
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &caKey.PublicKey, caKey)
		if err != nil {
			panic(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			panic(err)
		}
		return c
	}()
)

// issue is a certificate from the test CA for pub, in PEM, with cn as its
// subject and names as its DNS names.
func issue(t testing.TB, pub crypto.PublicKey, cn string, names ...string) string {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		DNSNames:     names,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, caCert, pub, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// TestCSR: the key is 600, the effective user's and P-256, in a new ssl
// folder of 755. The request reads, is signed by that key, and names the
// domain. A second call keeps the key.
func TestCSR(t *testing.T) {
	s := newServer(t)
	req := s.csr()
	if fi, err := os.Lstat(s.ssl()); err != nil || fi.Mode() != fs.ModeDir|0o755 {
		t.Fatalf("ssl folder: %v, %v", fi, err)
	}
	fi, err := os.Lstat(s.key())
	if err != nil || fi.Mode() != 0o600 || int(fi.Sys().(*syscall.Stat_t).Uid) != s.sys.UID {
		t.Fatalf("key: %v, %v", fi, err)
	}
	keyText := read(t, s.key())
	key, err := parseKey([]byte(keyText))
	if err != nil {
		t.Fatal(err)
	}
	if err := req.CheckSignature(); err != nil {
		t.Fatal(err)
	}
	if !key.PublicKey.Equal(req.PublicKey) {
		t.Fatal("the request is not for the key")
	}
	if req.Subject.String() != "CN=shop.example" || len(req.DNSNames) != 0 {
		t.Fatalf("subject %q, names %q", req.Subject, req.DNSNames)
	}
	again := s.csr()
	if read(t, s.key()) != keyText || !key.PublicKey.Equal(again.PublicKey) {
		t.Fatal("a second call changed the key")
	}
	if got := names(t, s.ssl()); len(got) != 1 {
		t.Fatalf("left %q", got)
	}
}

// TestCSRKeyRefused: a key that is there but a link, readable by group or
// others, or not a P-256 key as ssl-csr writes it, is refused and kept.
func TestCSRKeyRefused(t *testing.T) {
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	good := func(s *server) string {
		s.csr()
		return read(s.t, s.key())
	}
	for _, c := range []struct {
		name  string
		setup func(s *server)
	}{
		{"a link to a good key", func(s *server) {
			text := good(s)
			other := filepath.Join(s.ssl(), "other")
			s.write(other, text, 0o600)
			os.Remove(s.key())
			s.symlink(other, s.key())
		}},
		{"readable by group", func(s *server) { good(s); s.chmod(s.key(), 0o640) }},
		{"readable by others", func(s *server) { good(s); s.chmod(s.key(), 0o604) }},
		{"a folder", func(s *server) { s.mkdir(s.ssl()); s.mkdir(s.key()) }},
		{"a P-384 key", func(s *server) { s.mkdir(s.ssl()); s.write(s.key(), pkcs8(t, p384), 0o600) }},
		{"an Ed25519 key", func(s *server) { s.mkdir(s.ssl()); s.write(s.key(), pkcs8(t, ed), 0o600) }},
		{"text after the key", func(s *server) { s.write(s.key(), good(s)+"x\n", 0o600) }},
		{"text before the key", func(s *server) { s.write(s.key(), "x\n"+good(s), 0o600) }},
		{"an EC PRIVATE KEY block", func(s *server) {
			s.mkdir(s.ssl())
			key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			der, _ := x509.MarshalECPrivateKey(key)
			s.write(s.key(), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der})), 0o600)
		}},
		{"empty", func(s *server) { s.mkdir(s.ssl()); s.write(s.key(), "", 0o600) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newServer(t)
			c.setup(s)
			before := snapshot(t, s)
			s.stdout.Reset()
			err := CSR(s.env(""), "shop.example")
			if !refusal.Is(err) || s.stdout.Len() != 0 {
				t.Fatalf("got %v, printed %q", err, s.stdout.String())
			}
			t.Log(err)
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}

func pkcs8(t *testing.T, key any) string {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// snapshot is what a refused command must leave as it was: the ssl folder
// and sites-enabled.
func snapshot(t *testing.T, s *server) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range []string{s.ssl(), s.enabled()} {
		fi, err := os.Lstat(dir)
		if err != nil {
			b.WriteString(dir + " missing\n")
			continue
		}
		b.WriteString(dir + " " + fi.Mode().String() + "\n")
		if !fi.IsDir() {
			continue
		}
		for _, name := range names(t, dir) {
			path := filepath.Join(dir, name)
			fi, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			b.WriteString(path + " " + fi.Mode().String())
			if target, err := os.Readlink(path); err == nil {
				b.WriteString(" -> " + target)
			} else if data, err := os.ReadFile(path); err == nil {
				b.WriteString(" " + string(data))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// TestWrite: a certificate for the key and the domain is written whole,
// 644, as one PEM block. Line breaks around it, CRLF and a wildcard name
// pass too.
func TestWrite(t *testing.T) {
	for name, stdin := range map[string]func(cert string) string{
		"as it came":           func(cert string) string { return cert },
		"line breaks around":   func(cert string) string { return "\n\r\n" + cert + "\n\n" },
		"CRLF":                 func(cert string) string { return strings.ReplaceAll(cert, "\n", "\r\n") },
		"no line break at end": func(cert string) string { return strings.TrimSuffix(cert, "\n") },
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			req := s.csr()
			cert := issue(t, req.PublicKey, "shop.example", "shop.example")
			s.write(s.crt(), "old\n", 0o644)
			s.stdout.Reset()
			if err := Write(s.env(stdin(cert)), "shop.example"); err != nil {
				t.Fatal(err)
			}
			if got := read(t, s.crt()); got != cert {
				t.Fatalf("wrote %q", got)
			}
			if fi, err := os.Lstat(s.crt()); err != nil || fi.Mode() != 0o644 {
				t.Fatalf("got %v, %v", fi, err)
			}
			if got := s.stdout.String(); got != "written: certificate /etc/nginx/ssl/shop.example.crt\n" {
				t.Fatalf("printed %q", got)
			}
			if got := names(t, s.ssl()); len(got) != 2 {
				t.Fatalf("left %q", got)
			}
		})
	}
	s := newServer(t)
	req := s.csr()
	if err := Write(s.env(issue(t, req.PublicKey, "example", "*.example")), "shop.example"); err != nil {
		t.Fatalf("a wildcard name: %v", err)
	}
}

// TestWriteRefused: more or other than one certificate, or a certificate for
// another key or domain, writes nothing.
func TestWriteRefused(t *testing.T) {
	s := newServer(t)
	req := s.csr()
	key := read(t, s.key())
	cert := issue(t, req.PublicKey, "shop.example", "shop.example")
	block, _ := pem.Decode([]byte(cert))
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	request := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: req.Raw}))
	for name, stdin := range map[string]string{
		"two certificates":                cert + cert,
		"the certificate and its CA":      cert + string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caCert.Raw})),
		"a key block":                     key,
		"a key block and the certificate": key + cert,
		"text before":                     "subject=CN=shop.example\n" + cert,
		"text after":                      cert + "x",
		"spaces around":                   " " + cert,
		"a PEM header":                    strings.Replace(cert, "-----\n", "-----\nProc-Type: 4,ENCRYPTED\n\n", 1),
		"a request":                       request,
		"another key's certificate":       issue(t, &other.PublicKey, "shop.example", "shop.example"),
		"another domain's certificate":    issue(t, req.PublicKey, "blog.example", "blog.example"),
		"the domain only as CN":           issue(t, req.PublicKey, "shop.example"),
		"over 64 KiB":                     cert + strings.Repeat("\n", MaxCert+1-len(cert)),
		"not PEM":                         string(block.Bytes),
		"base64 that isn't a certificate": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n",
		"base64 that doesn't read":        "-----BEGIN CERTIFICATE-----\nAA=A\n-----END CERTIFICATE-----\n",
		"empty":                           "",
	} {
		before := snapshot(t, s)
		s.stdout.Reset()
		err := Write(s.env(stdin), "shop.example")
		if !refusal.Is(err) || exists(s.crt()) || s.stdout.Len() != 0 || snapshot(t, s) != before {
			t.Errorf("%s: got %v", name, err)
		}
		t.Logf("%s: %v", name, err)
	}
}

// TestWriteWithoutKey: ssl-csr comes first, whether the ssl folder is there
// or not.
func TestWriteWithoutKey(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for name, setup := range map[string]func(s *server){
		"no ssl folder": func(s *server) {},
		"no key":        func(s *server) { s.mkdir(s.ssl()) },
	} {
		s := newServer(t)
		setup(s)
		err := Write(s.env(issue(t, &key.PublicKey, "shop.example", "shop.example")), "shop.example")
		if !refusal.Is(err) || !strings.Contains(err.Error(), "ssl-csr first") || exists(s.crt()) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// TestRemove: refused while the vhost is enabled. After vhost-disable, the
// certificate and the key go. A second call changes nothing.
func TestRemove(t *testing.T) {
	s := newServer(t)
	req := s.csr()
	if err := Write(s.env(issue(t, req.PublicKey, "shop.example", "shop.example")), "shop.example"); err != nil {
		t.Fatal(err)
	}
	s.enable()
	if err := Remove(s.env(""), "shop.example"); !refusal.Is(err) || !exists(s.crt()) || !exists(s.key()) {
		t.Fatalf("enabled: got %v", err)
	}
	if err := vhost.Disable(s.env(""), "shop.example"); err != nil {
		t.Fatal(err)
	}
	s.stdout.Reset()
	if err := Remove(s.env(""), "shop.example"); err != nil {
		t.Fatal(err)
	}
	if got := names(t, s.ssl()); len(got) != 0 {
		t.Fatalf("left %q", got)
	}
	if err := Remove(s.env(""), "shop.example"); err != nil {
		t.Fatal(err)
	}
	if got := s.stdout.String(); got != "removed: certificate and key of shop.example\nno certificate or key for shop.example, nothing changed\n" {
		t.Fatalf("printed %q", got)
	}
}

// TestRemoveOnlyOne: a key without a certificate goes too; without the ssl
// folder nothing changes.
func TestRemoveOnlyOne(t *testing.T) {
	s := newServer(t)
	if err := Remove(s.env(""), "shop.example"); err != nil || exists(s.ssl()) {
		t.Fatalf("no ssl folder: %v", err)
	}
	s.csr()
	if err := Remove(s.env(""), "shop.example"); err != nil || exists(s.key()) {
		t.Fatalf("only the key: %v", err)
	}
}

// TestRemoveRefused: an entry that isn't a regular file, or a sites-enabled
// entry that isn't the vhost's link, removes nothing.
func TestRemoveRefused(t *testing.T) {
	for name, setup := range map[string]func(s *server){
		"the certificate a link":   func(s *server) { s.symlink("/etc/passwd", s.crt()) },
		"the certificate a folder": func(s *server) { s.mkdir(s.crt()) },
		"a sites-enabled file": func(s *server) {
			s.write(filepath.Join(s.enabled(), "shop.example"), "server {}\n", 0o644)
		},
		"a sites-enabled link to elsewhere": func(s *server) {
			s.symlink("/etc/passwd", filepath.Join(s.enabled(), "shop.example"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			s.csr()
			setup(s)
			before := snapshot(t, s)
			if err := Remove(s.env(""), "shop.example"); !refusal.Is(err) {
				t.Fatalf("got %v", err)
			}
			if after := snapshot(t, s); after != before {
				t.Fatalf("changed:\n%s\nto:\n%s", before, after)
			}
		})
	}
}

// TestVHostNamesTheFiles: the vhost names exactly the certificate and the
// key these commands write.
func TestVHostNamesTheFiles(t *testing.T) {
	text := string(vhost.Text("shop.example", "shop_example", "8.4"))
	ssl := nginx.Dir + "/" + nginx.SSL + "/"
	for _, line := range []string{
		"ssl_certificate " + ssl + certFile("shop.example") + ";",
		"ssl_certificate_key " + ssl + keyFile("shop.example") + ";",
	} {
		if !strings.Contains(text, "\n    "+line+"\n") {
			t.Errorf("the vhost has no line %q", line)
		}
	}
}

// commands are the certificate commands, by name.
var commands = []string{"ssl-csr", "ssl-write", "ssl-remove"}

// refused runs the command cmd for domain after setup, and fails unless it
// is refused and changes nothing. ssl-write gets a certificate for domain
// and the key ssl-csr made.
func refused(t *testing.T, cmd, domain string, setup func(s *server)) {
	t.Helper()
	s := newServer(t)
	pub := s.csr().PublicKey
	setup(s)
	before := snapshot(t, s)
	var err error
	switch cmd {
	case "ssl-csr":
		err = CSR(s.env(""), domain)
	case "ssl-write":
		err = Write(s.env(issue(t, pub, domain, domain)), domain)
	case "ssl-remove":
		err = Remove(s.env(""), domain)
	}
	if !refusal.Is(err) {
		t.Fatalf("got %v, want a refusal", err)
	}
	t.Log(err)
	if after := snapshot(t, s); after != before {
		t.Fatalf("changed:\n%s\nto:\n%s", before, after)
	}
}

// TestNotListed: a domain that isn't on the site list, or no site list at
// all, changes nothing in any command.
func TestNotListed(t *testing.T) {
	for _, cmd := range commands {
		t.Run("a domain not listed/"+cmd, func(t *testing.T) {
			refused(t, cmd, "other.example", func(s *server) {})
		})
		t.Run("no site list/"+cmd, func(t *testing.T) {
			refused(t, cmd, "shop.example", func(s *server) {
				if err := os.RemoveAll(s.listDir()); err != nil {
					s.t.Fatal(err)
				}
			})
		})
	}
}

// TestUntrusted: an ssl folder or nginx folder that isn't trusted refuses
// every command, and nothing changes.
func TestUntrusted(t *testing.T) {
	for name, setup := range map[string]func(s *server){
		"the ssl folder writable by others": func(s *server) { s.chmod(s.ssl(), 0o777) },
		"the ssl folder a link": func(s *server) {
			if err := os.Rename(s.ssl(), s.ssl()+".real"); err != nil {
				s.t.Fatal(err)
			}
			s.symlink(nginx.SSL+".real", s.ssl())
		},
		"nginx's folder writable by others": func(s *server) { s.chmod(s.sys.Nginx, 0o777) },
	} {
		for _, cmd := range commands {
			t.Run(name+"/"+cmd, func(t *testing.T) { refused(t, cmd, "shop.example", setup) })
		}
	}
}
