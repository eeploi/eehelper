package minisign

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

// FuzzParseSignature: no input panics, and a signature that verifies has the
// genuine signature, trusted comment and comment signature.
func FuzzParseSignature(f *testing.F) {
	good := read(f, "message.txt.minisig")
	f.Add(good)
	f.Add(read(f, "message.txt.legacy.minisig"))
	f.Add(good[:len(good)/2])
	f.Add([]byte("untrusted comment: \n\ntrusted comment: \n\n"))
	k := key(f, "test.pub")
	message := read(f, "message.txt")
	genuine := strings.SplitN(string(good), "\n", 2)[1]
	f.Fuzz(func(t *testing.T, data []byte) {
		s, err := ParseSignature(data)
		if err != nil {
			return
		}
		if strings.Contains(s.TrustedComment(), "\n") {
			t.Fatalf("trusted comment with a newline: %q", s.TrustedComment())
		}
		if k.Verify(s, bytes.NewReader(message)) == nil && strings.SplitN(string(data), "\n", 2)[1] != genuine {
			t.Fatalf("accepted a changed signature: %q", data)
		}
	})
}

// FuzzParsePublicKey: no input panics, and an accepted key is exactly the
// base64 of what was read.
func FuzzParsePublicKey(f *testing.F) {
	good := keyLine(f, read(f, "test.pub"))
	f.Add(good)
	f.Add(keyLine(f, read(f, "other.pub")))
	f.Add(good + "\n")
	f.Add(good[:len(good)-1])
	f.Fuzz(func(t *testing.T, text string) {
		k, err := ParsePublicKey(text)
		if err != nil {
			return
		}
		raw := append(append([]byte("Ed"), k.keyID[:]...), k.key...)
		if base64.StdEncoding.EncodeToString(raw) != text {
			t.Fatalf("accepted %q, which is not its own encoding", text)
		}
	})
}
