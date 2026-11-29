// Package ids provides sortable, collision-resistant identifiers and tokens.
package ids

import (
	"crypto/rand"
	"encoding/base32"
	"encoding/hex"
	"strings"
	"time"
)

const crockford = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// New returns a 26-character ULID (48-bit millisecond timestamp + 80 random bits).
func New() string {
	var b [16]byte
	ms := uint64(time.Now().UnixMilli())
	for i := 5; i >= 0; i-- {
		b[i] = byte(ms)
		ms >>= 8
	}
	if _, err := rand.Read(b[6:]); err != nil {
		panic("ids: entropy source failed: " + err.Error())
	}
	return encodeCrockford(b)
}

func encodeCrockford(b [16]byte) string {
	// 128 bits -> 26 base32 chars (130 bits, top 2 zero).
	var out [26]byte
	var acc uint64
	var bits uint
	idx := 0
	for _, by := range b {
		acc = acc<<8 | uint64(by)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out[idx] = crockford[(acc>>bits)&31]
			idx++
		}
	}
	if bits > 0 {
		out[idx] = crockford[(acc<<(5-bits))&31]
		idx++
	}
	return string(out[:idx])
}

// Valid reports whether s looks like an id produced by New.
func Valid(s string) bool {
	if len(s) != 26 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune(crockford, r) {
			return false
		}
	}
	return true
}

// Random returns n cryptographically random bytes hex encoded (2n chars).
func Random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("ids: entropy source failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// Raw returns n cryptographically random bytes.
func Raw(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("ids: entropy source failed: " + err.Error())
	}
	return b
}

// Secret returns an URL-safe random string of n bytes of entropy.
func Secret(n int) string {
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(Raw(n)))
}
