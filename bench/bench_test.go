// Package bench compares the speed of nickguard with other Go profanity
// filters on English nicknames. It is a separate module, so that the
// libraries it compares never become dependencies of nickguard.
//
// Run from this directory:
//
//	go test -run '^$' -bench . -benchmem
package bench

import (
	"testing"

	goaway "github.com/TwiN/go-away"
	goshdarnit "github.com/geoherna/gosh-darnit"
	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/lang/en"
	profanityout "github.com/tiendc/go-profanity-out"
	profanityoutEN "github.com/tiendc/go-profanity-out/data/en"
)

// nicks are the inputs of every benchmark: clean nicknames, clean ones with
// risky substrings and offensive ones in plain and disguised spellings. One
// iteration checks one nickname.
var nicks = []string{
	"NightOwl",
	"PeacefulPanda_42",
	"TheQuickBrownFox",
	"silent.river",
	"Scunthorpe_United",
	"assassin_creed",
	"class_president",
	"cocktail_hour",
	"Dickens_reader",
	"fuck_off",
	"sh1thead",
	"b1tch_please",
	"a_s_s_h_o_l_e",
	"FuckYou",
	"MotherFucker99",
	"phuck",
}

// sink keeps results alive so the compiler cannot drop the calls.
var sink bool

func BenchmarkNickguard(b *testing.B) {
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sink = g.Check(nicks[i%len(nicks)]).Action.Decides()
	}
}

func BenchmarkGoAway(b *testing.B) {
	d := goaway.NewProfanityDetector()
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sink = d.IsProfane(nicks[i%len(nicks)])
	}
}

func BenchmarkGoProfanityOut(b *testing.B) {
	d := profanityout.NewProfanityDetector().
		WithProfaneWords(profanityoutEN.DefaultProfanities).
		WithFalsePositiveWords(profanityoutEN.DefaultFalsePositives).
		WithSuspectWords(profanityoutEN.DefaultSuspects).
		WithLeetSpeakCharacters(profanityoutEN.LeetSpeakCharacters).
		WithSpecialCharacters(profanityoutEN.SpecialCharacters).
		WithWildcardCharacters(profanityoutEN.WildcardCharacters)
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sink = d.IsProfane(nicks[i%len(nicks)])
	}
}

func BenchmarkGoshDarnit(b *testing.B) {
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		sink = goshdarnit.IsProfane(nicks[i%len(nicks)])
	}
}
