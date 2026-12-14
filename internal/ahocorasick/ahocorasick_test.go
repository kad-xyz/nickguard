package ahocorasick

import (
	"math/rand"
	"reflect"
	"sort"
	"sync"
	"testing"
)

type match struct{ pattern, start, end int }

func runes(ss ...string) [][]rune {
	out := make([][]rune, len(ss))
	for i, s := range ss {
		out[i] = []rune(s)
	}
	return out
}

func collect(a *Automaton, text string) []match {
	var got []match
	a.Find([]rune(text), func(p, s, e int) bool {
		got = append(got, match{p, s, e})
		return true
	})
	sort.Slice(got, func(i, j int) bool {
		if got[i].end != got[j].end {
			return got[i].end < got[j].end
		}
		if got[i].start != got[j].start {
			return got[i].start < got[j].start
		}
		return got[i].pattern < got[j].pattern
	})
	return got
}

func TestFindClassic(t *testing.T) {
	a := Build(runes("he", "she", "his", "hers"))
	got := collect(a, "ushers")
	want := []match{{1, 1, 4}, {0, 2, 4}, {3, 2, 6}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindOverlapping(t *testing.T) {
	a := Build(runes("aa"))
	got := collect(a, "aaaa")
	want := []match{{0, 0, 2}, {0, 1, 3}, {0, 2, 4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindCyrillic(t *testing.T) {
	a := Build(runes("хуй"))
	got := collect(a, "охуйх")
	want := []match{{0, 1, 4}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindEmptyInputs(t *testing.T) {
	tests := []struct {
		name     string
		patterns [][]rune
		text     string
	}{
		{"empty text", runes("he", "she"), ""},
		{"empty pattern set", nil, "ushers"},
		{"only empty patterns", runes("", ""), "ushers"},
		{"both empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := Build(tt.patterns)
			calls := 0
			a.Find([]rune(tt.text), func(int, int, int) bool {
				calls++
				return true
			})
			if calls != 0 {
				t.Fatalf("callback called %d times, want 0", calls)
			}
		})
	}
}

func TestBuildSkipsEmptyKeepsIndices(t *testing.T) {
	a := Build(runes("", "he", "", "she"))
	got := collect(a, "she")
	want := []match{{3, 0, 3}, {1, 1, 3}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindDuplicatePatterns(t *testing.T) {
	a := Build(runes("ab", "ab"))
	got := collect(a, "ab")
	want := []match{{0, 0, 2}, {1, 0, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFindStopsOnFalse(t *testing.T) {
	a := Build(runes("aa"))
	calls := 0
	a.Find([]rune("aaaa"), func(p, s, e int) bool {
		calls++
		if p != 0 || s != 0 || e != 2 {
			t.Errorf("first match = (%d,%d,%d), want (0,0,2)", p, s, e)
		}
		return false
	})
	if calls != 1 {
		t.Fatalf("callback called %d times, want 1", calls)
	}
}

func TestNilAutomaton(t *testing.T) {
	var a *Automaton
	a.Find([]rune("text"), func(int, int, int) bool {
		t.Fatal("callback must not be called on nil automaton")
		return true
	})
}

func TestFindMatchesNaive(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	alphabet := []rune("abй")
	word := func(maxLen int) []rune {
		w := make([]rune, rng.Intn(maxLen+1))
		for i := range w {
			w[i] = alphabet[rng.Intn(len(alphabet))]
		}
		return w
	}
	for iter := 0; iter < 300; iter++ {
		patterns := make([][]rune, rng.Intn(8))
		for i := range patterns {
			patterns[i] = word(4)
		}
		text := string(word(20))
		var want []match
		tr := []rune(text)
		for end := 1; end <= len(tr); end++ {
			for start := 0; start < end; start++ {
				for p, pat := range patterns {
					if len(pat) > 0 && string(tr[start:end]) == string(pat) {
						want = append(want, match{p, start, end})
					}
				}
			}
		}
		sort.Slice(want, func(i, j int) bool {
			if want[i].end != want[j].end {
				return want[i].end < want[j].end
			}
			if want[i].start != want[j].start {
				return want[i].start < want[j].start
			}
			return want[i].pattern < want[j].pattern
		})
		got := collect(Build(patterns), text)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("patterns %q text %q: got %v, want %v", patterns, text, got, want)
		}
	}
}

func TestFindConcurrent(t *testing.T) {
	a := Build(runes("he", "she", "his", "hers"))
	want := collect(a, "ushers")
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if got := collect(a, "ushers"); !reflect.DeepEqual(got, want) {
					t.Errorf("got %v, want %v", got, want)
					return
				}
			}
		}()
	}
	wg.Wait()
}

func TestFindDoesNotAllocate(t *testing.T) {
	a := Build(runes("he", "she", "his", "hers"))
	text := []rune("ushershishe")
	fn := func(int, int, int) bool { return true }
	if n := testing.AllocsPerRun(100, func() { a.Find(text, fn) }); n != 0 {
		t.Fatalf("Find allocates %v times per run, want 0", n)
	}
}
