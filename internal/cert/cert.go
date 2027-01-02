// Package cert holds a site's certificate and its private key, and their
// commands: ssl-csr, ssl-write and ssl-remove.
//
// D-31: the key is /etc/nginx/ssl/<domain>.key and the certificate
// /etc/nginx/ssl/<domain>.crt, the two files the vhost names. /etc/nginx and
// its ssl folder are trusted folders, and every file goes through
// internal/trust. Each command takes only a domain on the site list, and
// holds the list's lock from that check until its change is done. None tests
// or reloads nginx.
package cert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"

	"github.com/eeploi/eehelper/internal/cmdenv"
	"github.com/eeploi/eehelper/internal/nginx"
	"github.com/eeploi/eehelper/internal/refusal"
	"github.com/eeploi/eehelper/internal/siteuser"
	"github.com/eeploi/eehelper/internal/trust"
)

// Env is what a command works with.
type Env = cmdenv.Env

const (
	// MaxCert caps what ssl-write reads on stdin.
	MaxCert = 64 << 10
	// maxKey caps the key file. ssl-csr writes about 240 bytes.
	maxKey = 4 << 10
)

func keyFile(domain string) string  { return domain + ".key" }
func certFile(domain string) string { return domain + ".crt" }

// CSR makes the private key of domain when it has none, and prints a
// certificate request for it.
//
// D-32: a new key is ECDSA P-256, PKCS#8 PEM, written whole, 600 from its
// first byte. A key that is there is kept, and must be a trusted file, 600,
// as CSR writes it. The request's subject is CN=<domain>. stdout gets the
// request's one PEM block and nothing else.
func CSR(env Env, domain string) error {
	_, _, _, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	dir, err := openSSL(env, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	key, err := readKey(dir, domain)
	if errors.Is(err, fs.ErrNotExist) {
		key, err = makeKey(dir, domain)
	}
	if err != nil {
		return err
	}
	req := &x509.CertificateRequest{Subject: pkix.Name{CommonName: domain}}
	der, err := x509.CreateCertificateRequest(rand.Reader, req, key)
	if err != nil {
		return err
	}
	return pem.Encode(env.Stdout, &pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})
}

// Write writes the certificate of domain, from stdin.
//
// D-33: one PEM certificate, at most 64 KiB, for the domain's key and
// covering the domain. Without a key it is refused. It is written whole,
// 644. stdin is read before the lock, so a slow caller holds up no other
// call.
func Write(env Env, domain string) error {
	cert, err := readCert(env.Stdin)
	if err != nil {
		return err
	}
	_, _, _, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	noKey := refusal.New("no key for %s: ssl-csr first", domain)
	dir, err := openSSL(env, false)
	if errors.Is(err, fs.ErrNotExist) {
		return noKey
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	key, err := readKey(dir, domain)
	if errors.Is(err, fs.ErrNotExist) {
		return noKey
	}
	if err != nil {
		return err
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		return refusal.New("the certificate is not for the key of %s", domain)
	}
	// Its DNS names, a wildcard one too; never the subject's CN.
	if cert.VerifyHostname(domain) != nil {
		return refusal.New("the certificate's names don't cover %s", domain)
	}
	if _, err := dir.Regular(certFile(domain)); err != nil {
		return refusal.Of(err)
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err := dir.WriteFile(certFile(domain), data, 0o644); err != nil {
		return err
	}
	_, err = fmt.Fprintf(env.Stdout, "written: certificate %s/%s/%s\n", nginx.Dir, nginx.SSL, certFile(domain))
	return err
}

// Remove takes the certificate and the key of domain away.
//
// D-34: refused while sites-enabled has the domain's link. Every check
// comes first. Then the certificate goes, then the key. When neither is
// there, nothing changes.
func Remove(env Env, domain string) error {
	_, _, _, done, err := siteuser.LockDomain(env.System, domain)
	if err != nil {
		return err
	}
	defer done()
	enabled, err := linked(env, domain)
	if err != nil {
		return err
	}
	if enabled {
		return refusal.New("the vhost of %s is enabled: vhost-disable first", domain)
	}
	dir, err := openSSL(env, false)
	if errors.Is(err, fs.ErrNotExist) {
		return none(env, domain)
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	names := []string{certFile(domain), keyFile(domain)}
	var there []string
	for _, name := range names {
		ok, err := dir.Regular(name)
		if err != nil {
			return refusal.Of(err)
		}
		if ok {
			there = append(there, name)
		}
	}
	if len(there) == 0 {
		return none(env, domain)
	}
	for _, name := range there {
		if err := dir.Remove(name); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(env.Stdout, "removed: certificate and key of %s\n", domain)
	return err
}

// none says that domain has no certificate or key to remove.
func none(env Env, domain string) error {
	_, err := fmt.Fprintf(env.Stdout, "no certificate or key for %s, nothing changed\n", domain)
	return err
}

// openSSL opens nginx's ssl folder, trusted like nginx's folder (D-13). With
// create, a missing one is made, 755. Without, a missing one gives an error
// that is fs.ErrNotExist.
func openSSL(env Env, create bool) (*trust.Dir, error) {
	ssl, err := openSub(env, nginx.SSL, create)
	if !create && errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return ssl, refusal.Of(err)
}

// linked reports whether nginx's sites-enabled has the link of domain. An
// entry there that isn't that link is refused (D-26).
func linked(env Env, domain string) (bool, error) {
	enabled, err := openSub(env, nginx.Enabled, false)
	if err != nil {
		return false, refusal.Of(err)
	}
	defer enabled.Close()
	return nginx.Linked(enabled, domain)
}

// openSub opens the folder name in nginx's folder, both trusted (D-13). Only
// a missing name gives an error that is fs.ErrNotExist.
func openSub(env Env, name string, create bool) (*trust.Dir, error) {
	dir, err := trust.Open(env.System.Nginx, env.System.UID)
	if err != nil {
		return nil, refusal.New("nginx's folder: %v", err)
	}
	defer dir.Close()
	sub, err := dir.Sub(name, create)
	if err != nil {
		return nil, fmt.Errorf("nginx's %s folder: %w", name, err)
	}
	return sub, nil
}

// readKey reads the key of domain in dir. One that isn't there gives an
// error that is fs.ErrNotExist. One that isn't a trusted file, mode 600,
// with a P-256 key as makeKey writes it, is refused.
func readKey(dir *trust.Dir, domain string) (*ecdsa.PrivateKey, error) {
	data, err := dir.ReadPrivate(keyFile(domain), maxKey)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err != nil {
		return nil, refusal.Of(err)
	}
	key, err := parseKey(data)
	if err != nil {
		return nil, refusal.New("%s: %v", filepath.Join(dir.Path(), keyFile(domain)), err)
	}
	return key, nil
}

// makeKey makes a P-256 key for domain and writes it in dir, whole, 600.
// trust's temp file is 600 before the key goes in (D-15).
func makeKey(dir *trust.Dir, domain string) (*ecdsa.PrivateKey, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := dir.WriteFile(keyFile(domain), data, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// parseKey reads a key file: exactly one PEM block PRIVATE KEY, as Go
// encodes it, holding an ECDSA P-256 key in PKCS#8.
func parseKey(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" || len(block.Headers) != 0 || !bytes.Equal(pem.EncodeToMemory(block), data) {
		return nil, errors.New("not one PEM private key")
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := k.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errors.New("not a P-256 key")
	}
	return key, nil
}

// certPEM is the one shape ssl-write takes: one PEM certificate block, its
// base64 in lines of at most 76 characters, with nothing around it but line
// breaks, each LF or CRLF.
var certPEM = regexp.MustCompile(`\A(?:\r?\n)*-----BEGIN CERTIFICATE-----\r?\n((?:[A-Za-z0-9+/=]{1,76}\r?\n)+)-----END CERTIFICATE-----(?:\r?\n)*\z`)

// readCert reads one certificate from r, at most MaxCert bytes.
func readCert(r io.Reader) (*x509.Certificate, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxCert+1))
	if err != nil {
		return nil, fmt.Errorf("stdin: %w", err)
	}
	if len(data) > MaxCert {
		return nil, refusal.New("stdin: larger than %d bytes", MaxCert)
	}
	return parseCert(data)
}

// parseCert reads data as certPEM, and its base64 as one X.509
// certificate. What is refused is never printed: only why.
func parseCert(data []byte) (*x509.Certificate, error) {
	m := certPEM.FindSubmatch(data)
	if m == nil {
		return nil, refusal.New("stdin: not one PEM certificate, with only line breaks around it")
	}
	// The decoder skips the line breaks; Strict refuses stray padding bits.
	der, err := base64.StdEncoding.Strict().DecodeString(string(m[1]))
	if err != nil {
		return nil, refusal.New("stdin: the certificate's base64 doesn't read")
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, refusal.New("stdin: not an X.509 certificate")
	}
	return cert, nil
}
