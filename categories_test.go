package nickguard_test

import (
	"testing"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/rule"
)

// catPack describes hate and politics categories on synthetic rules.
func catPack() nickguard.Pack {
	return nickguard.Pack{
		Name:     "c",
		Language: testLang,
		Rules: []rule.Rule{
			r("этнос", rule.Token, rule.Block, "hate_ethnic", "c"),
			r("радуга", rule.Token, rule.Block, "hate_lgbt", "c"),
			r("политик", rule.Token, rule.Review, "politics_figure", "c"),
			r("внешнее", rule.Token, rule.Block, "external", "c"),
		},
		Categories: []nickguard.Category{
			{Name: "hate_ethnic", Group: "hate", Default: true},
			{Name: "hate_lgbt", Group: "hate", Default: true},
			{Name: "politics_figure", Group: "politics", Default: false},
		},
	}
}

func TestCategoryOptions(t *testing.T) {
	g := newGuard(t, nickguard.WithoutCategories("profanity"))
	expectAction(t, g, "хуй", rule.None)
	expectAction(t, g, "мудак", rule.Block)

	g = newGuard(t, nickguard.WithOnlyCategories("abuse"))
	expectAction(t, g, "мудак", rule.Block)
	expectAction(t, g, "хуй", rule.None)
	expectAction(t, g, "казино", rule.None)

	g = newGuard(t, nickguard.WithCategoryAction("profanity", rule.Review))
	d := expectAction(t, g, "хуй", rule.Review)
	if len(d.Findings) != 1 || d.Findings[0].Action != rule.Review || d.Findings[0].Rule.Action != rule.Block {
		t.Fatalf("want an effective Review finding of a Block rule, got %+v", d.Findings)
	}

	g = newGuard(t, nickguard.WithCategoryAction("profanity", rule.Off))
	expectAction(t, g, "хуй", rule.None)
}

func TestCategoryPrefixAndDefaults(t *testing.T) {
	g, err := nickguard.New(nickguard.WithPacks(catPack()))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "этнос", rule.Block)
	expectAction(t, g, "радуга", rule.Block)
	expectAction(t, g, "политик", rule.None)  // disabled by default
	expectAction(t, g, "внешнее", rule.Block) // undescribed category is enabled

	g, err = nickguard.New(nickguard.WithPacks(catPack()), nickguard.WithoutCategories("hate_*"))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "этнос", rule.None)
	expectAction(t, g, "радуга", rule.None)
	expectAction(t, g, "внешнее", rule.Block)

	g, err = nickguard.New(nickguard.WithPacks(catPack()), nickguard.WithCategories("politics_*"))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "политик", rule.Review)

	// WithoutCategories applies after WithCategories.
	g, err = nickguard.New(nickguard.WithPacks(catPack()),
		nickguard.WithCategories("politics_*"), nickguard.WithoutCategories("politics_figure"))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "политик", rule.None)

	// WithOnlyCategories replaces the defaults and the other options.
	g, err = nickguard.New(nickguard.WithPacks(catPack()),
		nickguard.WithoutCategories("politics_*"), nickguard.WithOnlyCategories("politics_*"))
	if err != nil {
		t.Fatal(err)
	}
	expectAction(t, g, "политик", rule.Review)
	expectAction(t, g, "этнос", rule.None)
	expectAction(t, g, "внешнее", rule.None)
}

func TestAllowIgnoresCategoryFilter(t *testing.T) {
	g := newGuard(t, nickguard.WithOnlyCategories("profanity"))
	expectAction(t, g, "оскорблять", rule.None)
	expectAction(t, g, "оскорблять_хуй", rule.Block)
}
