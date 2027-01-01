package minisign

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The files in testdata were made with the minisign tool (2.0.1) and a key
// made for these tests only; its secret key was thrown away:
//
//	minisign -G -E -W -p test.pub -s test.key
//	minisign -G -E -W -p other.pub -s other.key
//	minisign -S -s test.key -m message.txt -x message.txt.minisig -t 'file:message.txt for the tests'
//	minisign -S -l -s test.key -m message.txt -x message.txt.legacy.minisig -t 'file:message.txt legacy'

func read(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// keyLine is the key line of a minisign .pub file, as minisign -P takes it.
func keyLine(t testing.TB, pub []byte) string {
	t.Helper()
	lines := strings.Split(string(pub), "\n")
	if len(lines) < 2 {
		t.Fatalf("not a minisign public key file: %q", pub)
	}
	return lines[1]
}

func key(t testing.TB, name string) *PublicKey {
	t.Helper()
	k, err := ParsePublicKey(keyLine(t, read(t, name)))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func check(t testing.TB, k *PublicKey, sig, message []byte) error {
	t.Helper()
	s, err := ParseSignature(sig)
	if err != nil {
		return err
	}
	return k.Verify(s, bytes.NewReader(message))
}

func TestAcceptsGoodSignature(t *testing.T) {
	sig := read(t, "message.txt.minisig")
	s, err := ParseSignature(sig)
	if err != nil {
		t.Fatal(err)
	}
	if err := key(t, "test.pub").Verify(s, bytes.NewReader(read(t, "message.txt"))); err != nil {
		t.Fatal(err)
	}
	if got := s.TrustedComment(); got != "file:message.txt for the tests" {
		t.Errorf("trusted comment %q", got)
	}
}

func TestRefusesWrongKey(t *testing.T) {
	err := check(t, key(t, "other.pub"), read(t, "message.txt.minisig"), read(t, "message.txt"))
	if !errors.Is(err, ErrWrongKey) {
		t.Fatalf("got %v, want ErrWrongKey", err)
	}
}

func TestRefusesOtherKeyWithSameKeyID(t *testing.T) {
	k := key(t, "other.pub")
	k.keyID = key(t, "test.pub").keyID
	err := check(t, k, read(t, "message.txt.minisig"), read(t, "message.txt"))
	if !errors.Is(err, ErrBadSignature) {
		t.Fatalf("got %v, want ErrBadSignature", err)
	}
}

func TestRefusesChangedFile(t *testing.T) {
	message := read(t, "message.txt")
	for i := range message {
		changed := bytes.Clone(message)
		changed[i] ^= 1
		if err := check(t, key(t, "test.pub"), read(t, "message.txt.minisig"), changed); !errors.Is(err, ErrBadSignature) {
			t.Fatalf("byte %d changed: got %v, want ErrBadSignature", i, err)
		}
	}
	longer := append(bytes.Clone(message), '\n')
	if err := check(t, key(t, "test.pub"), read(t, "message.txt.minisig"), longer); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("a byte added: got %v, want ErrBadSignature", err)
	}
}

func TestRefusesChangedTrustedComment(t *testing.T) {
	for _, comment := range []string{"file:message.txt for the test", "file:message.txt for the tests ", "", "file:other.txt for the tests"} {
		sig := strings.Replace(string(read(t, "message.txt.minisig")), "trusted comment: file:message.txt for the tests\n", "trusted comment: "+comment+"\n", 1)
		if err := check(t, key(t, "test.pub"), []byte(sig), read(t, "message.txt")); !errors.Is(err, ErrTrustedComment) {
			t.Errorf("comment %q: got %v, want ErrTrustedComment", comment, err)
		}
	}
}

func TestIgnoresUntrustedComment(t *testing.T) {
	sig := strings.Replace(string(read(t, "message.txt.minisig")), "signature from minisign secret key", "anything", 1)
	if err := check(t, key(t, "test.pub"), []byte(sig), read(t, "message.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestRefusesLegacySignature(t *testing.T) {
	_, err := ParseSignature(read(t, "message.txt.legacy.minisig"))
	if !errors.Is(err, ErrLegacy) {
		t.Fatalf("got %v, want ErrLegacy", err)
	}
}

func TestRefusesCutOffSignature(t *testing.T) {
	sig := read(t, "message.txt.minisig")
	for n := 0; n < len(sig); n++ {
		if _, err := ParseSignature(sig[:n]); err == nil {
			t.Fatalf("cut off at %d of %d bytes: accepted", n, len(sig))
		}
	}
}

func TestRefusesMalformedSignature(t *testing.T) {
	good := string(read(t, "message.txt.minisig"))
	lines := strings.Split(good, "\n")
	cases := map[string]string{
		"carriage returns":       strings.ReplaceAll(good, "\n", "\r\n"),
		"no untrusted comment":   strings.Join(lines[1:], "\n"),
		"comment prefix changed": strings.Replace(good, "untrusted comment: ", "untrusted comment:", 1),
		"trusted prefix changed": strings.Replace(good, "trusted comment: ", "Trusted comment: ", 1),
		"a line added":           good + "\n",
		"a line wrapped":         strings.Replace(good, lines[1], lines[1][:40]+"\n"+lines[1][40:], 1),
		"space in base64":        strings.Replace(good, lines[3], " "+lines[3][1:], 1),
		"URL-safe base64":        strings.Replace(good, lines[1], strings.NewReplacer("+", "-", "/", "_").Replace(lines[1]), 1),
		"unknown algorithm":      strings.Replace(good, lines[1], "RV"+lines[1][2:], 1),
		"too long":               strings.Replace(good, "signature from minisign secret key", strings.Repeat("x", MaxSignatureSize), 1),
		"empty":                  "",
	}
	for name, sig := range cases {
		if _, err := ParseSignature([]byte(sig)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: got %v, want ErrMalformed", name, err)
		}
	}
}

func TestRefusesMalformedKey(t *testing.T) {
	good := keyLine(t, read(t, "test.pub"))
	for name, text := range map[string]string{
		"the whole file":   string(read(t, "test.pub")),
		"newline at end":   good + "\n",
		"cut off":          good[:len(good)-4],
		"wrong algorithm":  "RV" + good[2:],
		"newline inside":   good[:20] + "\n" + good[21:],
		"a space in front": " " + good[1:],
		"empty":            "",
	} {
		if _, err := ParsePublicKey(text); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: got %v, want ErrMalformed", name, err)
		}
	}
}

// TestFreshSignature signs a new file with the minisign tool and a new key,
// and checks it. CI sets REQUIRE_MINISIGN=1, so there it never skips.
func TestFreshSignature(t *testing.T) {
	tool, err := exec.LookPath("minisign")
	if err != nil {
		if os.Getenv("REQUIRE_MINISIGN") == "1" {
			t.Fatal("minisign not found")
		}
		t.Skip("minisign not found")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(tool, args...)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("minisign %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	// minisign 2 makes SLH-DSA keys unless told -E; older versions have no -E.
	gen := []string{"-G", "-W", "-p", "fresh.pub", "-s", "fresh.key"}
	if help, _ := exec.Command(tool, "-h").CombinedOutput(); strings.Contains(string(help), "-E ") {
		gen = append(gen, "-E")
	}
	run(gen...)
	message := []byte(strings.Repeat("a fresh file\n", 1000))
	if err := os.WriteFile(filepath.Join(dir, "fresh.txt"), message, 0o600); err != nil {
		t.Fatal(err)
	}
	run("-S", "-s", "fresh.key", "-m", "fresh.txt", "-x", "fresh.txt.minisig", "-t", "fresh comment")

	pub, err := os.ReadFile(filepath.Join(dir, "fresh.pub"))
	if err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(filepath.Join(dir, "fresh.txt.minisig"))
	if err != nil {
		t.Fatal(err)
	}
	k, err := ParsePublicKey(keyLine(t, pub))
	if err != nil {
		t.Fatal(err)
	}
	if err := check(t, k, sig, message); err != nil {
		t.Fatal(err)
	}
	if err := check(t, k, sig, append(message, 'x')); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("changed file: got %v, want ErrBadSignature", err)
	}
	if err := check(t, key(t, "test.pub"), sig, message); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("other key: got %v, want ErrWrongKey", err)
	}
}
