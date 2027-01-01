// Package minisign checks minisign signatures made with an Ed25519 key.
//
// D-6: our own check, with BLAKE2b from golang.org/x/crypto; no tool, no library.
package minisign

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/crypto/blake2b"
)

// MaxSignatureSize caps a signature file. minisign's own are about 300 bytes.
const MaxSignatureSize = 4096

var (
	ErrMalformed      = errors.New("minisign: malformed key or signature")
	ErrLegacy         = errors.New("minisign: legacy signature (Ed) refused, only prehashed (ED)")
	ErrWrongKey       = errors.New("minisign: signed with another key")
	ErrBadSignature   = errors.New("minisign: the signature does not match the file")
	ErrTrustedComment = errors.New("minisign: the signature does not match the trusted comment")
)

// PublicKey is a minisign Ed25519 public key.
type PublicKey struct {
	keyID [8]byte
	key   ed25519.PublicKey
}

// Signature is a parsed prehashed minisign signature.
type Signature struct {
	keyID          [8]byte
	signature      []byte
	trustedComment string
	global         []byte
}

// TrustedComment is the signed comment. Trust it only after Verify.
func (s *Signature) TrustedComment() string { return s.trustedComment }

// ParsePublicKey reads a key as minisign -P takes it: one base64 line, no comment.
func ParsePublicKey(text string) (*PublicKey, error) {
	raw, err := decode(text, 2+8+ed25519.PublicKeySize)
	if err != nil || string(raw[:2]) != "Ed" {
		return nil, ErrMalformed
	}
	k := &PublicKey{key: ed25519.PublicKey(raw[10:])}
	copy(k.keyID[:], raw[2:10])
	return k, nil
}

// ParseSignature reads a .minisig file: an untrusted comment, the signature,
// the trusted comment and its signature, each line ending in a newline.
func ParseSignature(data []byte) (*Signature, error) {
	text := string(data)
	if len(data) > MaxSignatureSize || !strings.HasSuffix(text, "\n") {
		return nil, ErrMalformed
	}
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "untrusted comment: ") {
		return nil, ErrMalformed
	}
	comment, ok := strings.CutPrefix(lines[2], "trusted comment: ")
	if !ok {
		return nil, ErrMalformed
	}
	raw, err := decode(lines[1], 2+8+ed25519.SignatureSize)
	if err != nil {
		return nil, ErrMalformed
	}
	global, err := decode(lines[3], ed25519.SignatureSize)
	if err != nil {
		return nil, ErrMalformed
	}
	// D-7: only a prehashed signature (ED); a legacy one (Ed) is refused.
	switch string(raw[:2]) {
	case "ED":
	case "Ed":
		return nil, ErrLegacy
	default:
		return nil, ErrMalformed
	}
	s := &Signature{signature: raw[10:], trustedComment: comment, global: global}
	copy(s.keyID[:], raw[2:10])
	return s, nil
}

// Verify checks that sig signs message and its trusted comment with key k.
func (k *PublicKey) Verify(sig *Signature, message io.Reader) error {
	if sig.keyID != k.keyID {
		return ErrWrongKey
	}
	h, err := blake2b.New512(nil)
	if err != nil {
		return err
	}
	if _, err := io.Copy(h, message); err != nil {
		return fmt.Errorf("minisign: reading the file: %w", err)
	}
	if !ed25519.Verify(k.key, h.Sum(nil), sig.signature) {
		return ErrBadSignature
	}
	signed := append(append([]byte{}, sig.signature...), sig.trustedComment...)
	if !ed25519.Verify(k.key, signed, sig.global) {
		return ErrTrustedComment
	}
	return nil
}

// decode reads standard base64 of exactly n bytes. Go's decoder skips
// newlines, so every character is checked first.
func decode(text string, n int) ([]byte, error) {
	if len(text) != base64.StdEncoding.EncodedLen(n) {
		return nil, ErrMalformed
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		if !('A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '+' || c == '/' || c == '=') {
			return nil, ErrMalformed
		}
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != n {
		return nil, ErrMalformed
	}
	return raw, nil
}
