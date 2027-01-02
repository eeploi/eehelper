package cert

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/eeploi/eehelper/internal/refusal"
)

// FuzzReadCert: whatever comes on stdin, only one certificate ever passes:
// one BEGIN and one END line, only line breaks around them, and the one
// block's bytes are the certificate that was read. Every other input is a
// refusal.
func FuzzReadCert(f *testing.F) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert := issue(f, &key.PublicKey, "shop.example", "shop.example")
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	for _, seed := range []string{
		cert,
		"\r\n" + strings.ReplaceAll(cert, "\n", "\r\n") + "\n",
		"\r" + cert,
		cert + "\r",
		cert + "\r\r\n",
		cert + cert,
		keyPEM + cert,
		cert + keyPEM,
		"x" + cert,
		strings.Replace(cert, "-----\n", "-----\nProc-Type: 4,ENCRYPTED\n\n", 1),
		strings.Replace(cert, "CERTIFICATE", "X509 CERTIFICATE", 2),
		"-----BEGIN CERTIFICATE-----\n-----END CERTIFICATE-----\n",
		"-----BEGIN CERTIFICATE-----\nAA==\nAA==\n-----END CERTIFICATE-----\n",
		"",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := readCert(bytes.NewReader(data))
		if err != nil {
			if !refusal.Is(err) {
				t.Fatalf("not a refusal: %v", err)
			}
			return
		}
		if len(data) > MaxCert {
			t.Fatalf("read %d bytes", len(data))
		}
		if n := bytes.Count(data, []byte("-----BEGIN")); n != 1 {
			t.Fatalf("%d BEGIN lines", n)
		}
		if n := bytes.Count(data, []byte("-----END")); n != 1 {
			t.Fatalf("%d END lines", n)
		}
		inner := bytes.Trim(data, "\r\n")
		if !bytes.HasPrefix(inner, []byte("-----BEGIN CERTIFICATE-----")) || !bytes.HasSuffix(inner, []byte("-----END CERTIFICATE-----")) {
			t.Fatalf("more than line breaks around the block: %q", data)
		}
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(bytes.Trim(rest, "\r\n")) != 0 {
			t.Fatalf("not one PEM certificate: %q", data)
		}
		if !bytes.Equal(block.Bytes, c.Raw) {
			t.Fatal("read other bytes than the block's")
		}
		if _, err := x509.ParseCertificate(c.Raw); err != nil {
			t.Fatal(err)
		}
	})
}

// FuzzParseKey: a key file passes only as makeKey writes it: one PEM block
// PRIVATE KEY as Go encodes it, holding a P-256 key, with nothing else.
func FuzzParseKey(f *testing.F) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKCS8PrivateKey(key)
	good := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	der384, _ := x509.MarshalPKCS8PrivateKey(p384)
	for _, seed := range [][]byte{
		good,
		append(good, '\n'),
		append([]byte("\n"), good...),
		bytes.ReplaceAll(good, []byte("\n"), []byte("\r\n")),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der384}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: der}),
		nil,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		k, err := parseKey(data)
		if err != nil {
			return
		}
		if k.Curve != elliptic.P256() {
			t.Fatal("not P-256")
		}
		block, _ := pem.Decode(data)
		if !bytes.Equal(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: block.Bytes}), data) {
			t.Fatalf("more than the one block: %q", data)
		}
	})
}
