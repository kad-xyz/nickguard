package nickguard

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"testing"
	"unicode"
)

// skeletonV1UniverseSHA256 is the SHA-256 of the SkeletonV1 keys of the
// whole frozen universe, see skeletonUniverseDigest. It must never change:
// a different digest means that a key changed, through the Go toolchain or
// golang.org/x/text.
const skeletonV1UniverseSHA256 = "c79e8b9bf76aa9eb6fe5d25e85e3767ade62012605cb34e6e11683f703031edb"

// skeletonDriftBases are the base letters combined with every nonspacing
// mark: Latin vowels and consonants that carry diacritics most often, and
// Cyrillic and Greek letters whose precomposed forms the key folds.
var skeletonDriftBases = []rune{'a', 'c', 'e', 'i', 'n', 'o', 's', 'u', 'y', 'z', 'и', 'α'}

// skeletonUniverseDigest hashes, in this order, the key of every code point
// of skeletonV1Known alone, between "a" and "b" and doubled, then the key of
// every base of skeletonDriftBases followed by every nonspacing mark of
// skeletonV1Nonspacing. Each key is written with its length before it, so
// that the keys cannot run together.
func skeletonUniverseDigest() string {
	h := sha256.New()
	put := func(s string) {
		k := SkeletonV1(s)
		h.Write(binary.BigEndian.AppendUint32(nil, uint32(len(k))))
		h.Write([]byte(k))
	}
	eachRune(skeletonV1Known, func(r rune) {
		c := string(r)
		put(c)
		put("a" + c + "b")
		put(c + c)
	})
	for _, b := range skeletonDriftBases {
		eachRune(skeletonV1Nonspacing, func(m rune) { put(string(b) + string(m)) })
	}
	return hex.EncodeToString(h.Sum(nil))
}

// eachRune calls fn for every code point of t in ascending order.
func eachRune(t *unicode.RangeTable, fn func(rune)) {
	for _, rr := range t.R16 {
		for r := rune(rr.Lo); r <= rune(rr.Hi); r += rune(rr.Stride) {
			fn(r)
		}
	}
	for _, rr := range t.R32 {
		for r := rune(rr.Lo); r <= rune(rr.Hi); r += rune(rr.Stride) {
			fn(r)
		}
	}
}

// TestSkeletonV1UniverseDrift pins the keys of every code point the key
// knows, alone and in context, and of letters with every combining mark.
func TestSkeletonV1UniverseDrift(t *testing.T) {
	if got := skeletonUniverseDigest(); got != skeletonV1UniverseSHA256 {
		t.Fatalf("SkeletonV1 universe SHA-256 = %s, want %s: a key changed, which SkeletonV1 must never do", got, skeletonV1UniverseSHA256)
	}
}
