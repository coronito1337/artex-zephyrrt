// Package oobnode implements the standalone ARTEX OOB node: public protocol
// listeners, a SQLite event/session spool, encrypted local transcripts, and an
// authenticated admin API consumed by the ARTEX panel.
package oobnode

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var tokenRE = regexp.MustCompile(`oob_[0-9a-f]{32}`)

// ExtractToken returns the first oob_ token found in s.
func ExtractToken(s string) string {
	return tokenRE.FindString(strings.ToLower(s))
}

// ExtractTokenFromHost returns the first token label from a hostname.
func ExtractTokenFromHost(host string) string {
	return tokenRE.FindString(strings.ToLower(host))
}

// ExtractSentinel finds the reverse-shell sentinel token in initial stager
// bytes. Accepted first lines are "OOB1:<token>" and "ARTEX-OOB-TOKEN:<token>"
// (optionally surrounded by whitespace). It returns the token and the remaining
// bytes after the sentinel line, which are real shell output.
func ExtractSentinel(chunk []byte) (token string, rest []byte) {
	text := string(chunk)
	idx := strings.Index(text, "OOB1:")
	if idx < 0 {
		idx = strings.Index(text, "ARTEX-OOB-TOKEN")
	}
	if idx < 0 {
		return ExtractToken(text), chunk
	}
	lineStart := strings.LastIndex(text[:idx], "\n")
	if lineStart < 0 {
		lineStart = 0
	} else {
		lineStart++
	}
	nl := strings.Index(text[idx:], "\n")
	if nl < 0 {
		tok := ExtractToken(text[idx:])
		return tok, nil
	}
	lineEnd := idx + nl
	tok := ExtractToken(text[lineStart:lineEnd])
	if tok == "" {
		tok = ExtractToken(text[lineEnd:])
	}
	rest = chunk[lineEnd+1:]
	return tok, rest
}

// LoadOrCreateKey reads a 32-byte key from path or creates one with mode 0600.
func LoadOrCreateKey(path string) ([]byte, error) {
	if b, err := os.ReadFile(path); err == nil {
		raw, derr := hex.DecodeString(strings.TrimSpace(string(b)))
		if derr == nil && len(raw) == 32 {
			return raw, nil
		}
		if len(b) == 32 {
			return b, nil
		}
		return nil, fmt.Errorf("node key %s is invalid", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, []byte(hex.EncodeToString(key)), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

type sealer struct{ aead cipher.AEAD }

func newSealer(key []byte) (*sealer, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &sealer{aead: aead}, nil
}

func (s *sealer) seal(plain []byte) ([]byte, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return append(nonce, s.aead.Seal(nil, nonce, plain, nil)...), nil
}

func (s *sealer) open(ciphertext []byte) ([]byte, error) {
	n := s.aead.NonceSize()
	if len(ciphertext) < n {
		return nil, errors.New("sealed blob too short")
	}
	return s.aead.Open(nil, ciphertext[:n], ciphertext[n:], nil)
}

// NewUUID returns a random RFC 4122 version 4 UUID string.
func NewUUID() string {
	b := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// RandomHex returns n random bytes hex-encoded.
func RandomHex(n int) string {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func nowUTC() time.Time { return time.Now().UTC() }

// SanitizeText strips NUL/control bytes (except tab/newline) and bounds length.
func SanitizeText(s string, max int) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' || r >= 0x20 {
			if r == 0x7f || (r >= 0x80 && r < 0xa0) {
				continue
			}
			b.WriteRune(r)
		}
		if max > 0 && b.Len() >= max {
			break
		}
	}
	return b.String()
}
