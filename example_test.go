package nickguard_test

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"unicode"

	"github.com/kad-xyz/nickguard"
	"github.com/kad-xyz/nickguard/form"
	"github.com/kad-xyz/nickguard/lang/en"
	"github.com/kad-xyz/nickguard/lang/ru"
	"github.com/kad-xyz/nickguard/rule"
	"github.com/kad-xyz/nickguard/source/file"
)

func ExampleGuard_Check() {
	g, err := nickguard.New(
		nickguard.WithPacks(ru.Pack(), en.Pack()),
		nickguard.WithChecks(form.Default()...),
	)
	if err != nil {
		log.Fatal(err)
	}

	d := g.Check("xX_ХуЙ_Xx")
	f := d.Findings[0]
	fmt.Println(d.Action, f.Code, f.Category, f.View, f.Span)

	fmt.Println(g.Check("Scunthorpe").Action)
	// Output:
	// BLOCK rule.match profanity cyr {3 6}
	// NONE
}

func ExampleGuard_Check_form() {
	g, err := nickguard.New(nickguard.WithChecks(form.Default()...))
	if err != nil {
		log.Fatal(err)
	}
	for _, nick := range []string{"ab", "Иванov", "www.example.com", "Иван_Ivan"} {
		d := g.Check(nick)
		var codes []string
		for _, f := range d.Findings {
			codes = append(codes, f.Code)
		}
		fmt.Println(nick, d.Action, codes)
	}
	// Output:
	// ab BLOCK [form.too_short]
	// Иванov BLOCK [form.mixed_scripts]
	// www.example.com BLOCK [form.url_like]
	// Иван_Ivan NONE []
}

func ExampleGuard_Check_letters() {
	// Russian letters and single spaces, no digits.
	g, err := nickguard.New(nickguard.WithChecks(
		form.Length(3, 20),
		form.Letters("абвгдеёжзийклмнопрстуфхцчшщъыьэюя"),
		form.NoDigits(),
		form.Charset(" "),
		form.NoSeparatorEdges(),
		form.MaxSeparatorRun(1),
	))
	if err != nil {
		log.Fatal(err)
	}
	for _, nick := range []string{"Золотой Щит", "Иван2", "Їжак", "Иван Ivan"} {
		d := g.Check(nick)
		var codes []string
		for _, f := range d.Findings {
			codes = append(codes, f.Code)
		}
		fmt.Println(nick, d.Action, codes)
	}
	// Output:
	// Золотой Щит NONE []
	// Иван2 BLOCK [form.digits]
	// Їжак BLOCK [form.disallowed_letter]
	// Иван Ivan BLOCK [form.disallowed_letter]
}

func ExampleDecision_Mask() {
	g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
	if err != nil {
		log.Fatal(err)
	}
	d := g.Check("the_fuck")
	fmt.Println(d.Mask(nickguard.MaskAll, '*'))
	fmt.Println(d.Mask(nickguard.MaskKeepFirst, '*'))
	fmt.Println(d.Mask(nickguard.MaskKeepFirstLast, '*'))
	// Output:
	// the_****
	// the_f***
	// the_f**k
}

func ExampleSkeletonV1() {
	fmt.Println(nickguard.SkeletonV1("Аdm1n")) // a Cyrillic "А" and a digit "1"
	fmt.Println(nickguard.SkeletonV1("a_d_m_i_n"))
	fmt.Println(nickguard.SkeletonV1("player3") == nickguard.SkeletonV1("playere"))
	// Output:
	// admin
	// admin
	// false
}

func ExampleGuard_Reload() {
	dir, err := os.MkdirTemp("", "nickguard-example")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() { _ = os.RemoveAll(dir) }()

	rules := "pattern;action;match;category;locale\n" +
		"spamking;BLOCK;TOKEN;advertising;\n"
	if err := os.WriteFile(filepath.Join(dir, "rules.csv"), []byte(rules), 0o600); err != nil {
		fmt.Println(err)
		return
	}

	g, err := nickguard.New(
		nickguard.WithPacks(en.Pack()),
		nickguard.WithSources(file.New(dir)),
	)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(g.Check("spamking").Action) // New does not read sources

	if err := g.Reload(context.Background()); err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(g.Check("spamking").Action)
	// Output:
	// NONE
	// BLOCK
}

func Example_wordList() {
	rules := rule.FromWords(
		[]string{"spamking", "*casino*", "promo*", "*shop"},
		rule.Rule{Action: rule.Review, Category: "advertising"},
	)
	for _, r := range rules {
		fmt.Println(r.Pattern, r.Match, r.Action)
	}
	// Output:
	// spamking TOKEN REVIEW
	// casino CONTAINS REVIEW
	// promo PREFIX REVIEW
	// shop SUFFIX REVIEW
}

// longNumber is a custom check: it asks for review when a nickname ends
// in more than four digits.
type longNumber struct{}

func (longNumber) Check(in *nickguard.Input) []nickguard.Finding {
	end := len(in.Orig)
	start := end
	for start > 0 && unicode.IsDigit(in.Orig[start-1]) {
		start--
	}
	if end-start <= 4 {
		return nil
	}
	return []nickguard.Finding{{
		Code:   "custom.long_number",
		Action: rule.Review,
		Span:   nickguard.Span{Start: start, End: end},
	}}
}

func ExampleCheck() {
	g, err := nickguard.New(nickguard.WithChecks(longNumber{}))
	if err != nil {
		log.Fatal(err)
	}
	d := g.Check("player123456")
	fmt.Println(d.Action, d.Findings[0].Code, d.Findings[0].Span)
	// Output:
	// REVIEW custom.long_number {6 12}
}

// Example_configuration shows a service setup: both packs, category
// switches, form checks, a rule directory mounted from a ConfigMap and a
// reload handler.
func Example_configuration() {
	g, err := nickguard.New(
		nickguard.WithPacks(ru.Pack(), en.Pack()),
		nickguard.WithoutCategories("sexual"),
		nickguard.WithCategoryAction("advertising", rule.Review), // a category of our rule file
		nickguard.WithChecks(form.Default()...),
		nickguard.WithSources(file.New("/etc/nickguard/rules")),
		nickguard.WithOnReload(func(info nickguard.ReloadInfo) {
			if info.Err != nil {
				log.Printf("nickguard: reload: %v", info.Err)
			}
		}),
	)
	if err != nil {
		log.Fatal(err)
	}

	ctx := context.Background()
	if err := g.Reload(ctx); err != nil {
		log.Printf("nickguard: %v", err) // the built-in rules still work
	}
	go func() { _ = g.Run(ctx) }()

	_ = g.Check("new_player")
}
