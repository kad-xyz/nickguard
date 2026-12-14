package rule

import (
	"reflect"
	"testing"
)

func TestFromWords(t *testing.T) {
	defaults := Rule{Action: Block, Locale: "en", Category: "profanity"}
	got := FromWords([]string{"ass", "*fuck*", "shit*", "*hole"}, defaults)
	want := []Rule{
		{Pattern: "ass", Action: Block, Locale: "en", Category: "profanity", Match: Token},
		{Pattern: "fuck", Action: Block, Locale: "en", Category: "profanity", Match: Contains},
		{Pattern: "shit", Action: Block, Locale: "en", Category: "profanity", Match: Prefix},
		{Pattern: "hole", Action: Block, Locale: "en", Category: "profanity", Match: Suffix},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FromWords =\n %+v\nwant\n %+v", got, want)
	}
}

func TestFromWordsSkipsBlankAndNormalizes(t *testing.T) {
	got := FromWords([]string{"", "  ", "*", "**", " Shit* "}, Rule{Action: Review, Match: Exact})
	want := []Rule{{Pattern: "shit", Action: Review, Match: Prefix}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("FromWords = %+v, want %+v", got, want)
	}
}
