# nickguard

[Русская версия](README.ru.md)

nickguard is a Go library that decides whether a user may take a nickname.

- It matches the nickname against dictionary rules that see through common
  disguises: lookalike letters from other alphabets, digits and symbols in
  place of letters, transliteration, repeated letters, separators between
  letters, invisible characters and masked letters (`f**k`).
- Every rule carries an action (`BLOCK`, `REVIEW`, `RESERVED`, `ALLOW`,
  `OFF`) and a category, so a service decides what to reject outright, what
  to send to a moderator and what to switch off.
- Russian and English rules come as language packs, separate Go packages.
- Checks on the shape of a nickname: length, alphabets, mixed alphabets,
  digits only, separators, links.
- `SkeletonV1` gives a lookalike key for uniqueness checks: `аdmin` with a
  Cyrillic `а`, `Admin`, `adm1n` and `a_d_m_i_n` get the same key.
- Rules can be replaced while the service runs, from a file, a Kubernetes
  ConfigMap or a Postgres table.
- A command line tool checks nicknames, lints rule files and measures what a
  new rule would hit before it goes live.

nickguard is made for short user names. It does not moderate chat messages
or long texts, and it does no morphology or machine learning.

## Install

```sh
go get github.com/kad-xyz/nickguard
```

Go 1.23 or later. The only dependency is `golang.org/x/text`. The Postgres
rule source is a separate module, `github.com/kad-xyz/nickguard/source/postgres`,
so the main module does not depend on a database driver.

## Quick start

```go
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
// BLOCK rule.match profanity cyr {3 6}

fmt.Println(g.Check("Scunthorpe").Action)
// NONE
```

Imports: `github.com/kad-xyz/nickguard`, `.../form`, `.../lang/ru`,
`.../lang/en`. `Check` never panics, whatever the input, invalid UTF-8
included (a panic in a check of your own is not recovered and reaches the
caller). `Check`, `SkeletonV1` and `Reload` are safe for concurrent use.
Work and memory grow linearly with the length of the nickname, with a large
factor: about 600 MB is allocated for 1 MB of input, so limit the length
before calling `Check` (`form.Length` reports a long nickname, but only
after the check has run).

## Decisions

`Check` returns a `Decision`:

| Field | Meaning |
|---|---|
| `Nick` | the nickname as given |
| `Action` | the strictest action of the findings: `BLOCK` > `RESERVED` > `REVIEW` > `NONE` |
| `Findings` | every reason behind the decision, strictest first |

A `Finding` has a `Code`, an `Action`, the `Category` and `Severity` of the
rule, the matched `Rule` (nil for form and custom checks), a `Span` in runes
of the original nickname, and the `Pack` and `View` that found it. Codes are
stable strings and part of the API: `rule.match` (`nickguard.CodeRuleMatch`)
for dictionary rules, `form.*` for form checks, your own codes for your
checks.

`Check` always runs both the dictionary rules and the other checks; no check
stops the others. Findings are ordered by strictness; on a tie, dictionary
findings come before the others, so a service can say "this word is not
allowed" rather than "this character is not allowed".

`Decision.Mask` hides the spans of deciding findings:

```go
g, err := nickguard.New(nickguard.WithPacks(en.Pack()))
if err != nil {
	log.Fatal(err)
}
d := g.Check("the_fuck")
fmt.Println(d.Mask(nickguard.MaskAll, '*'))           // the_****
fmt.Println(d.Mask(nickguard.MaskKeepFirst, '*'))     // the_f***
fmt.Println(d.Mask(nickguard.MaskKeepFirstLast, '*')) // the_f**k
```

## Rules

A rule (`rule.Rule`) has a pattern, an action, a match mode, a category, a
locale, a severity (0 unset, 1 mild, 2 medium, 3 severe) and source fields
(`Source`, `SourceURL`, `Attribution`).

| Action | Effect |
|---|---|
| `BLOCK` | the nickname is not allowed |
| `REVIEW` | the nickname is suspicious; a person decides |
| `RESERVED` | a reserved name, protection against impersonation |
| `ALLOW` | allow list: removes every match that lies entirely inside its own match (`Scunthorpe`, `assassin`); see the limits below |
| `OFF` | removes the rule with the same key (locale, pattern, match mode) from earlier layers |
| `CANDIDATE` | a draft: parsed, kept out of checks; `nickguard dryrun` measures it |

| Match mode | Matches |
|---|---|
| `EXACT` | the whole nickname |
| `TOKEN` | a whole word |
| `PREFIX` | the start of a word |
| `SUFFIX` | the end of a word |
| `CONTAINS` | anywhere |

**Word boundaries.** A nickname is not split into words in advance. A match
is checked only at its two edges, on the original characters. An edge is a
word boundary when:

- the character outside is missing (start or end of the nickname) or a
  separator;
- one side is a letter and the other a digit that is not read as a letter
  (`dick1`, `shit12you`);
- a lower-case letter is followed by an upper-case one, on either edge
  (`BigDick`, `shitYou`, `BigDickFan`); an upper-case letter followed by a
  lower-case one is not a boundary (`xXshitXx` is not caught by a `shit`
  rule, `xX_shit_Xx` is);
- the two letters belong to different alphabets (`superхуй`).

What lies inside the match does not matter: `п1зда`, `xyй` and `fUcK` are
whole matches.

Digits and symbols that a view reads as letters (`1` as `i`, `$` as `s`)
are letters inside a match. Outside it, the word goes on only through
digits that reach a real letter: `c1ass`, `a55et` and `hu1k` are one word
each and pass. A symbol, a digit the view does not fold, and the digits `2`,
`4` and `8` (read as "to", "for", "ate") end the word: `shit4you` and
`shit!you` are caught. A match made only of digits is a number, not a word,
wherever it stands: `455`, `ivan_455`, `8008` and `Max19455` pass; `a55`,
`4ss`, `@$$` and `a_5_5` are words and are caught.

**Separators inside a match.** `CONTAINS` and `EXACT` ignore them. `TOKEN`,
`PREFIX` and `SUFFIX` cross separators only in letter-by-letter spelling,
where every piece between separators is one letter: `s_h_i_t` and `a_ss`
match, `as_s` and `pen_is_land` do not.

**Split words.** Since v0.1.2 the guard option `nickguard.WithSplitWords()`
lifts that limit: `TOKEN`, `PREFIX` and `SUFFIX` rules also match a word
broken by separators anywhere (`ху й`, `Вася ху й`, `sh_it`, `су ка`). The
outer edges of the match must still be word boundaries, so `Мох Уй` and
`Застрахуй` pass, and the span covers the word from its first piece to its
last. `ALLOW` rules, number codes, `CONTAINS` and `EXACT` are not affected.
The option is off by default; its cost is in Limitations.

**Number codes.** Since v0.1.1 a pattern made only of digits (`228`) is a
number code: only a view of numbers matches it (the Russian `num` view),
as a whole number, and only in `TOKEN` or `EXACT` mode; any other mode, and
a code in packs without such a view (the English pack alone), are dropped
with a warning in `ReloadInfo.Warnings`. In v0.1.0 such a pattern was read
as letters (`8008` caught `boob`). To catch a word written in digits, write
the word (`boob`): the views read `8008`-style spellings themselves where a
letter is present (`b00b`).

**Layers.** The rules of the packs come first, then each source in the order
of `WithSources`. A later rule with the same key replaces an earlier one (the
key ignores the case of the pattern and spaces around the pattern and the
locale), so a file or a table can switch off or change a built-in rule
without a new release of the library. The file format and how to write
rules are in [docs/RULES.md](docs/RULES.md).

## Matching

A rule pattern and a nickname go through the same normalization: NFKC,
removal of invisible characters, lower case, removal of diacritics (letters
of the pack alphabet keep theirs: Russian `й` stays `й`), the pack's own
folds (`ё` to `е`, Ukrainian `і` to `и`), the view table, collapsing of repeated letters and
removal of separators. A map back to the original characters is kept, so
spans and word boundaries always refer to the nickname as typed.

A pack declares one or more **views**; each folds text in its own way and
has its own automaton (Aho-Corasick over runes). A nickname goes through
every view of every connected pack.

| Pack | View | Folds | Catches |
|---|---|---|---|
| `ru` | `cyr` | Latin lookalikes, digits and symbols to Cyrillic (`x`→`х`, `y`→`у`, `i`→`и`, `3`→`з`, `0`→`о`, `@`→`а`) | `xyй`, `xyi`, `п1зда`, `пи3да` |
| `ru` | `lat` | Cyrillic transliterated to Latin, ambiguous spellings merged (`h`/`x`/`kh`, `y`/`i`/`j`, `c`/`k`, `v`/`w`, `f`/`ph`), digits and symbols for Latin letters (`1`→`i`, `0`→`o`, `4`→`a`) | `xuy`, `huy`, `khui`, `pizda`, `p1zda`, `pid0r` |
| `ru` | `mix` | Latin transliterated to Cyrillic, with the readings `lat` does not take: `y`→`у`, `c`→`с`, `3`→`з`, `4`→`ч`, `6`→`б`, `9`→`я`; `ya`/`ia`/`ja`→`я`, `yo`→`е`; Cyrillic kept, with `й`/`ы`→`и`, `э`→`е`, `ь`/`ъ` dropped | `hyi`, `mydak`, `syka`, `pi3da`, `bl9t`, `бл9ть`, `4urka` |
| `ru` | `num` | nothing: digits stay digits; only rules whose pattern is a number (codes) enter it, and no other view takes them | `228`, `ivan1488`, `14_88` |
| `en` | `lat` | Cyrillic, Greek, fullwidth and circled lookalikes to Latin, plus `4`→`a`, `3`→`e`, `$`→`s` and similar | `$hit`, `sh1t`, `ｆｕｃｋ` |

The `mix` view reads a word that mixes two disguises: transliteration with
lookalikes (`hyi`: `h` is transliterated, `y` looks like `у`) or with digits
for Cyrillic letters (`pi3da`, `bl9t`), and Cyrillic with such digits
(`бл9ть`). A word found by several views with the same rule and span is
reported once.

The Russian `lat` and `mix` views are coarser, so they admit only `BLOCK` and
`RESERVED` rules (and `ALLOW`), in every match mode (`huy` and `suka` are
caught there by `TOKEN` rules); a `CONTAINS` pattern enters them only if it
folds to at least 4 letters. This is a property of the rule: it is checked against the action
written in the rule, and `WithCategoryAction` changes only the action that is
reported. With `WithCategoryAction("impersonation", rule.Review)` both the
Latin `admin` and the Cyrillic `админ` get `REVIEW`; a `REVIEW` rule raised to
`BLOCK` stays out of `lat` and `mix` (`лох` is blocked, `loh` passes). `WithViewPolicy` changes these limits;
`WithNormalize` switches single normalization steps off.

**Repeats.** Repeated letters are collapsed in both the pattern and the
nickname, and a match is accepted only if each run of letters in the
nickname is at least as long as in the pattern: `хууй` matches `хуй`, `as`
does not match `ass`.

**Masked letters.** A `*` or `?` inside a word stands for exactly one
letter: `f**k`, `п*зда`. See the limits below.

## Language packs

```go
nickguard.WithPacks(ru.Pack(), en.Pack())
```

| Pack | Rules | Sources |
|---|---|---|
| `lang/ru` | 1437 | LDNOOBW Russian list (CC BY 4.0), djantimat (MIT), censor-text/profanity-list (Unlicense), the project's own list |
| `lang/en` | 644 | gosh-darnit, go-profanity-out, go-away (all MIT), two allow rules and 16 reserved names of the project |

Each rule keeps `source`, `source_url` and `attribution` of where it came
from. `ru.Pack(ru.WithoutRules())` connects the language without its rules,
so that only your own rules are checked. `Pack` returns a fresh copy on every
call, so you can edit its rules or view tables before passing it on; do not
change a pack (its rules, tables or categories) after `New`, since the guard
reads it again on every `Reload`. A pack of your own is a `nickguard.Pack` value: a name, a `normalize.Language`, view
policies, rules and categories.

## Categories

| Pack | Categories |
|---|---|
| `ru` | `profanity`, `abuse`, `sexual`, `hate_ethnic` (slurs and the neo-Nazi code `1488`), `hate_lgbt`, `drugs` (the drug article number `228`), `impersonation` |
| `en` | `profanity`, `abuse`, `sexual`, `hate_ethnic`, `hate_lgbt`, `hate_disability`, `extremism`, `child_abuse`, `impersonation` |

All built-in categories are on by default. A pack may declare a category off
by default (`nickguard.Category{DefaultOff: true}`; in the `categories.csv`
of the built-in packs, `off` in the `default` column); a category declared
without it, and one that no pack declares (for example one used only in your
own rule file), is on.

| Option | Effect |
|---|---|
| `WithCategories("my_slang")` | turn on categories a pack declares off by default (no built-in category is; `my_slang` stands for one declared by your own pack) |
| `WithoutCategories("sexual")` | turn categories off |
| `WithOnlyCategories(...)` | check only these categories |
| `WithCategoryAction("advertising", rule.Review)` | replace the action of a category (`advertising` stands for a category of your own rule file); an action that decides nothing (`rule.Allow`, `rule.Off`) switches the category's rules off |

A trailing `*` matches a prefix. `ALLOW` rules work whatever the category
options.

**Number codes.** The Russian pack blocks two numbers that are offensive in
Russian-language nicknames: `228` (the article of the Russian criminal code
on drugs; category `drugs`) and `1488` (a neo-Nazi code; `hate_ethnic`). They
are matched as a whole number only, with a letter, a separator or the edge
next to them: `ivan228`, `228ivan`, `xX228Xx`, `14_88` and `14-88` are
blocked, while `1228`, `2280`, `user2289` and `21488` are other numbers. `228`
is a popular meme, so many ordinary nicknames carry it; a service that does
not want it switches the category off with `WithoutCategories("drugs")`, or
the single rule with a row `228;OFF;TOKEN;;ru` in its own rule file or
table. Codes are ordinary rule rows: a service adds its own the same way
(`322;BLOCK;TOKEN;drugs;ru`).

## Form checks

Package `form`. Every check is separate, has its own code and reports
`BLOCK` unless `form.WithAction` says otherwise, for example
`form.NoURL(form.WithAction(rule.Review))`.

Form checks look at the characters as given, so pass nicknames in NFC
(`norm.NFC.String` of `golang.org/x/text/unicode/norm`): in a decomposed `й`
or `é` the accent is a combining mark of its own, which `Charset` rejects
and `NoSeparatorEdges` counts as a separator. Dictionary rules normalize the
nickname themselves.

| Code | Check |
|---|---|
| `form.too_short`, `form.too_long` | `Length(min, max)`: length in runes |
| `form.invalid_utf8` | `ValidUTF8()`: invalid bytes |
| `form.invisible_chars` | `NoInvisible()`: invisible and control characters |
| `form.disallowed_script` | `Scripts(tables)`: a letter outside the allowed alphabets |
| `form.disallowed_char` | `Charset(extra)`: a character that is not a letter, a digit or in `extra` |
| `form.disallowed_letter` | `Letters(alphabet)`: a letter that is not in `alphabet`, case ignored |
| `form.mixed_scripts` | `NoMixedScripts(scope)`: alphabets mixed inside a word or the whole nickname |
| `form.digits_only` | `NoDigitsOnly()`: digits and no letters |
| `form.digits` | `NoDigits()`: any digit, ASCII or not |
| `form.separator_edges` | `NoSeparatorEdges()`: a separator at the start or the end |
| `form.separator_run` | `MaxSeparatorRun(n)`: more than `n` separators in a row |
| `form.url_like` | `NoURL()`: a link or a domain (`http`, `www.`, `t.me/`, `site.com`) |

`form.Default()` is a set for nicknames: 3 to 20 runes, Latin and Cyrillic,
digits, `_`, `-` and `.`, no mixed alphabets inside a word, not digits only,
no separators at the edges or two in a row, nothing URL-like.

```go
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
// ab BLOCK [form.too_short]
// Иванov BLOCK [form.mixed_scripts]
// www.example.com BLOCK [form.url_like]
// Иван_Ivan NONE []
```

`Scripts` and `Charset` always admit digits and every letter of a script
(`Иван2` and the Ukrainian `Її` pass with Cyrillic). For a stricter rule,
such as Russian letters and single spaces only, combine `Letters` and
`NoDigits` with the other checks. `Letters` looks only at letters and
`NoDigits` only at digits; spaces and other characters stay with `Charset`.

```go
g, err := nickguard.New(nickguard.WithChecks(
	form.Length(3, 20),
	form.Letters("абвгдеёжзийклмнопрстуфхцчшщъыьэюя"),
	form.NoDigits(),
	form.Charset(" "),
	form.NoSeparatorEdges(),
	form.MaxSeparatorRun(1),
))
// Золотой Щит NONE []
// Иван2 BLOCK [form.digits]
// Їжак BLOCK [form.disallowed_letter]
// Иван Ivan BLOCK [form.disallowed_letter]
```

Once a space is allowed, a word split by it (`ху й`) passes the dictionary
rules unless the guard has `WithSplitWords()` (see Matching).

### Custom checks

A check is anything with a `Check(*nickguard.Input) []nickguard.Finding`
method. `Input` holds the nickname, its runes and its folded text in every
view.

```go
// longNumber asks for review when a nickname ends in more than four digits.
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

g, err := nickguard.New(nickguard.WithChecks(longNumber{}))
// g.Check("player123456"): REVIEW custom.long_number {6 12}
```

## Lookalike key

```go
fmt.Println(nickguard.SkeletonV1("Аdm1n")) // a Cyrillic "А" and a digit "1"
fmt.Println(nickguard.SkeletonV1("a_d_m_i_n"))
fmt.Println(nickguard.SkeletonV1("player3") == nickguard.SkeletonV1("playere"))
// admin
// admin
// false
```

`SkeletonV1` maps nicknames that look the same to one key. Store the key in a
column with a unique index and a new nickname that only imitates a taken one
is rejected by the database.

- Only visual twins are merged: Cyrillic, Greek, Armenian, fullwidth and
  circled letters to the Latin letter they look like; `0` and `o`; `1`, `l`,
  `i` and `|`. So `player1`, `playerl` and `playeri` share a key.
- No replacements by meaning: `player3` and `playere` differ. No
  transliteration: `Вася` and `Vasya` differ. Repeats are kept: `anna` and
  `ana` differ. Separators are dropped.
- The key ignores case by construction, and a letter whose capital is a
  twin of a Latin capital folds to that letter: `ВОВА` and `BOBA`, `ΝΙΚΕ`
  and `NIKE` share a key, and so do `вова` and `boba`. In the same way `ь`
  and `в` fold to `b`, and `г` to `r`.
- The key does not depend on packs, options or tables of the library.
- A nickname of separators only (`__`, `.-.`) gets an empty key. Do not
  store empty keys in a unique index: reject such nicknames with the form
  checks, or leave the key column `NULL` for them.

**The key of a nickname never changes.** The table and the character
universe (Unicode 15.0.0) are frozen and pinned by a golden test. A different
mapping would be a new function, `SkeletonV2`, next to this one.

`RESERVED` rules are matched twice: as ordinary rules through the views, and
by comparing the key of the whole nickname with the key of the pattern (such
findings have `View` `skeleton`, `nickguard.SkeletonView`). The key comparison runs for nicknames of up
to 256 runes.

## Updating rules at run time

```go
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
```

- `New` does no I/O: it builds the rule set from the packs. The first
  `Reload` reads the sources; the service decides whether a failed first
  `Reload` is fatal.
- `Run` keeps the set up to date: it polls sources that report a version,
  listens to sources that send events and reloads the rest at an interval.
  `WithPollInterval` sets that interval (30 s by default) for sources that do
  not choose their own through `Poller`.
- The set is immutable and swapped atomically; checks that are running
  finish on the old set.
- A source that fails keeps its last good rules (none if it never loaded);
  the other sources are still updated. If the set cannot be built, the old
  set stays. A failure never leaves the guard without rules.
- `WithOnReload` receives a `ReloadInfo` after every build: the state of
  each source, warnings about dropped rules, the rule count and the error.
  The handler runs under the reload lock: it must not block and must not
  call `Reload`.

**File or directory** (`source/file`, standard library only). A CSV file, or
a directory whose `*.csv` files are read in name order. The source hashes the
files at an interval (10 s by default), which also works with the symlink
swap Kubernetes uses to update a mounted ConfigMap.

**Postgres** (`github.com/kad-xyz/nickguard/source/postgres`, pgx v5). A rule
table with an `enabled` column and a version table that a trigger bumps on
every change, deletes included. The source polls the version (30 s by
default) and listens on a `LISTEN/NOTIFY` channel; when the connection
breaks it falls back to polling and reconnects.

```go
ctx := context.Background()
pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
if err != nil {
	log.Fatal(err)
}

schema, err := postgres.MigrationSQL(postgres.DefaultTable, postgres.DefaultChannel)
if err != nil {
	log.Fatal(err)
}
if _, err := pool.Exec(ctx, schema); err != nil {
	log.Fatal(err)
}

g, err := nickguard.New(
	// The pack supplies the views rules are matched in; the rules
	// themselves come from the table alone.
	nickguard.WithPacks(en.Pack(en.WithoutRules())),
	nickguard.WithSources(postgres.New(pool)),
)
if err != nil {
	log.Fatal(err)
}
if err := g.Reload(ctx); err != nil {
	log.Printf("nickguard: %v", err)
}
go func() { _ = g.Run(ctx) }()
```

The same schema for the default names is in
`source/postgres/migrations/001_init.sql`. Its `CHECK` constraints refuse a
row with an unknown action or match mode or a severity out of range, so a
typo cannot be stored and fail the whole load.

`LISTEN/NOTIFY` needs a session of its own and does not work through
PgBouncer in transaction pooling mode: there the source gets no events and
relies on polling, so choose the poll interval (`postgres.WithInterval`)
with that in mind, or give the source a direct connection.

**Your own source** implements `nickguard.Source` (`Name`, `Load`) and,
optionally, `Versioned` (a cheap version check), `Notifier` (change events)
and `Poller` (its own poll interval).

## Command line tool

```sh
go install github.com/kad-xyz/nickguard/cmd/nickguard@latest
```

| Command | Does | Exit code |
|---|---|---|
| `nickguard check [flags] [nickname...]` | prints the decision and findings for each nickname; without arguments reads one nickname per line from standard input | 0 all passed, 1 some got `BLOCK`, `RESERVED` or `REVIEW`, 2 error |
| `nickguard lint [--packs ru,en] file.csv...` | reports parse errors, duplicate keys, patterns that change on normalization, degenerate patterns, rules that do not match their own pattern, rules covered by a broader rule, unknown locales | 0 clean, 1 problems found, 2 error |
| `nickguard dryrun [--packs ru,en] --rules file.csv --nicks file.txt [--top N] [--json]` | counts how many nicknames of the list each rule of the file hits, the broadest rules first; `CANDIDATE` rules are measured as `REVIEW` | 0, or 2 on error |

Flags of `check`: `--packs ru,en` (the default), `--rules path` (a rule file
or directory on top of the packs; repeatable), `--categories list` (check
only these categories), `--no-form` (skip the form checks), `--json` (one
JSON object per nickname). A nickname that starts with `-` goes after `--`:

```sh
nickguard check -- -xX_fuck_Xx-
nickguard check --json --rules ./rules < nicks.txt
nickguard dryrun --rules new.csv --nicks nicks.txt --top 50
```

## Limitations

**Matching**

- Patterns and nicknames go through the same normalization. Covered:
  visual lookalikes, transliteration and mixed spellings (Russian pack),
  repeated letters,
  separators inside a word in letter-by-letter spelling, invisible
  characters and combining marks, camelCase boundaries.
- Whole-word rules (`TOKEN`, `PREFIX`, `SUFFIX`) cross separators only in
  letter-by-letter spelling: `s_h_i_t`, `a_s_s` and `a_ss` are caught,
  `sh_it` and `as_s` are not, unless the guard has `WithSplitWords()`.
- With `WithSplitWords()` two separate words that join into a rule word are
  matched too: `Ху Ли` is blocked by `хули`, `Crazy As S` by `ass`, and
  `pen_is_land` gets `REVIEW` from `penis`. On the test corpora (about 1,600
  clean nicknames, each also joined with the next one by a space) and on
  10,000 generated Russian "adjective noun" nicknames nothing was decided,
  but nicknames built from short syllables can be.
- An upper-case letter followed by a lower-case one is not a word boundary:
  `xXshitXx` is not caught (`xX_shit_Xx` is).
- The digit rule has accepted misses: a digit that reads as a letter and
  reaches a real letter continues the word, so `sHit1you`, `ass1a`, `my4ss`
  and `d1ck5ucker` pass.
- No `v`→`u` or `ph`→`f` folding in the English pack: `fvck` and `phuck`
  pass.
- No morphology: a form of a word that is not in the list and does not
  contain a listed root is not caught.

**Masked letters (`*`, `?`)**

- One symbol stands for exactly one letter.
- Only `BLOCK` rules, only patterns of at least 4 letters, at most half of
  the letters masked.
- Masks only strictly inside the word: `fuc*` and `*uck` are not caught.
- A doubled letter cannot be masked: `a**hole` is not caught.
- The masked pass has a work budget; in a very long nickname full of masks a
  match near the end may be missed.

**Allow rules**

- An allow match counts only inside one piece of the nickname, without
  separators: `mass` is allowed, but `Tom_ass` is blocked.
- A case change inside an allow match invalidates it unless the allowed word
  stands as a whole word: `TomAss` is blocked, while `MagnaCumLaude` and
  `PeaCock` pass. The flip side: when the whole allowed word stands alone,
  the library reads it as one allowed word even with a capital inside where a
  person sees two words, so `TheRapist` (allowed `therapist`) and `BigCumBer`
  pass.

**English pack**

- 644 rules: 357 `BLOCK`, 210 `REVIEW`, 16 `RESERVED` and 61 `ALLOW`, from
  three MIT libraries plus two allow rules and 16 reserved names of the
  project.
- Reserved service and staff names (`admin`, `moderator`, `support`,
  `official`, `staff`, `root`, `system`, `bot` and a few more) are matched as
  the whole nickname only (`EXACT`), with lookalikes (`ADMlN`, `Supp0rt`):
  `Admin2024` and `administrator_fan` pass.
- Mild words, and words that are also ordinary words or names, are `REVIEW`,
  not `BLOCK`.
- Only 13 words are matched inside glued lower-case text and across
  separators. 12 pass a mechanical rule: `assfucker`, `assfucking`,
  `buttfucker`, `buttfucking`, `masturbation`, `motherfucker`,
  `motherfuckers`, `motherfucking`, `pornographic`, `pornography`,
  `sonofabitch`, `sonuvabitch`; a word joins them only when it is at least
  6 letters long, lies inside no dictionary word, and blocks no clean
  nickname of the test corpora. One more, `fuck`, is matched this way by
  decision: `fuckyou`, `myfuckname`, `xXfuckXx` and `fu_ck` are blocked. Its
  known cost: names that hold f-u-c-k (the surname `Fuckel`) and junctions
  of a word ending in `f` or `fu` with one starting with `uck` or `ck`
  (`ChefUckermark`, `WolfUckfield`) are blocked too. Every other blocking English word is a
  whole-word rule: it is caught standing alone, at camelCase junctions,
  between digits or separators, with lookalikes, repeats, masked letters and
  letter-by-letter spelling, but not inside a glued lower-case nickname
  (`xbitchx`, `myshitname`) and not with a single separator inside (`sh_it`).
  The reason is precision: short words hide inside ordinary ones
  (`Scunthorpe`, `SmartAssistant`, `DebtCheck`).
- A service that prefers recall can add its own stricter rule in a rule
  file, for example:

  ```csv
  pattern;action;match;category;locale
  shit;BLOCK;CONTAINS;profanity;en
  ```

  It blocks `myshitname`, and also ordinary names such as `Dikshit` and
  `Harshit`. Expect false positives with short patterns, and try the file with
  `nickguard dryrun` on real nicknames first.
- Known false positives of repeat collapsing: `assess` (read as `asses`),
  `a552` (`5` reads as `s` next to a real letter), and `boot`, reserved as
  `bot`.

**Russian pack**

- 1437 rules from LDNOOBW (CC BY 4.0), djantimat (MIT),
  censor-text/profanity-list (Unlicense) and the project's own list.
- No political content.
- A Latin nickname that is an exact transliteration of a Russian obscenity
  is blocked even when it is a word in another language (`huevo`, `suka`,
  `debil`). The reserved `бот` in Latin reserves `boot` (`oo` collapses to
  `o`).
- Known false positives of transliteration: the Latin `Hui`, `Huy`,
  `Li_Hui` and `manda` are blocked, and, since the `mix` view reads `y` as
  `у`, the surnames `Eby` and `Hyett`, `Hyi` and `MyDacha` (read as `ебу`,
  `хует`, `хуи`, `мудач`), the Indonesian and Malay word and Croatian
  surname `Cuka`/`Čuka` (`c` reads as `с`, so `сука`), `Hyek` (`хуёк`),
  `Ebyt` (`ебут`) and `Suyka` (`сука`). The surnames `Eban` (`ебан`) and
  `Puzda` (the row for `Py3da`) are blocked too. Lift them with allow rules for the
  `en` locale only, for example `hui;ALLOW;TOKEN;;en` (and `huy`, `manda`,
  `eby`, `cuka` the same way): the Cyrillic `хуй` stays blocked. An allow rule with an empty
  locale enters the Russian views too and lifts the Cyrillic word as well.
- Number codes are matched in ASCII digits and in the digits that NFKC
  turns into them (fullwidth `２２８`, superscript, mathematical digits);
  other scripts' digits (`٢٢٨`) are not. A code split by separators counts
  only as groups of two digits or more with no other group of digits next to
  it: `14_88` and `ivan_14_88` are blocked, the version `2.28`, `2_2_8` and
  the dates `12.14.88`, `14.88.2000` are not. A contiguous code keeps the
  simple rule, so the `228` of a phone-like `+7-999-228-14-88` or
  `8-800-228` is blocked (its `14-88` is not); `89992281488` is not.
- Mixed spellings are read by one view each, so a word that needs a third
  reading passes unless it has a row of its own. The common ones have:
  `cyк4`, `syk4`, `myd4k`, `yebal`, `za1upa`, `yobaniy`, `sykinsyn`,
  `Py3da`, `eb4n` and the glued `sykablyat` are blocked. Others pass:
  `mydac` (`c` is `с` in `mix`, not `к`) and `нyi` (Cyrillic `н` for the
  Latin `h`). Add a row for a spelling you meet.
- A `ь` or `ъ` that a view drops does not end a word after it (`сукаь` is
  caught), but one before a word hides its start: `ьсука` and `ъхуй` pass.
- A contiguous number code is caught inside versions and decimals too:
  `v1.228.0`, `228.5`, `1488-1`.
- `WithViewPolicy("ru", "num", ...)` without `Numbers: true` turns the view
  into a letter view and switches the codes off (with a warning per code).

**Lookalike key**

- Only visual twins, no replacements by meaning.
- The key never changes after release, mistakes included; fixes go into a
  new version of the function.
- The key ignores case, so `вова` and `boba` collide; `ь` and `в` read as
  `b`, `г` as `r`.
- Characters added to Unicode after 15.0 are ignored by the key.
- `RESERVED` rules are compared by key only for nicknames of up to 256 runes.

**Hot reload**

- Rules are swapped atomically; a failing source keeps its last good rules.
- The `OnReload` handler runs under the reload lock: it must not block or
  call `Reload`.

## Comparison

nickguard borrows ideas and English word lists from three Go libraries
(with their MIT notices kept). What each of them does, as of the commits
listed in [NOTICE](NOTICE):

| | [go-away](https://github.com/TwiN/go-away) | [go-profanity-out](https://github.com/tiendc/go-profanity-out) | [gosh-darnit](https://github.com/geoherna/gosh-darnit) | nickguard |
|---|---|---|---|---|
| Matching | substring search (`strings.Contains`) after sanitizing; optional exact-word mode (`WithExactWord`) | whole words by default (radix tree); a `*` at an edge of a listed word relaxes it to prefix, suffix or substring, a `*` inside stands for any character | whole words only (Aho-Corasick, word boundaries checked on the original text) | per-rule mode: exact, word, prefix, suffix, substring |
| Built-in lists | English (profanities, false positives, false negatives) | English, in the `data/en` package, passed in by the caller | English, with severities, grouped by category | Russian and English packs |
| Other languages | through your own lists | through your own lists | no | language packs as Go packages; your own pack |
| Your own lists | yes (`WithCustomDictionary`) | yes (`WithProfaneWords`, `WithSuspectWords`, `WithFalsePositiveWords`) | no | rule files, Postgres, any `Source` |
| Allow list | false positives list | false positives list | no | `ALLOW` rules |
| Character replacements | yes, configurable (`WithCustomCharacterReplacements`) | yes, configurable (leetspeak, special and wildcard tables) | built-in leetspeak and homoglyph tables | per-view tables, configurable |
| Rule actions and categories | no | profane and suspect words | severities | actions, categories, severities, per-category switches |
| Masking | yes (`Censor`) | yes (`Censor`, configurable character) | yes, three modes | yes, three modes |
| Form checks | no | no | no | yes |
| Lookalike key | no | no | no | `SkeletonV1` |
| Hot reload | no | no | no | yes |
| Command line tool | no | no | no | yes |

## Benchmarks

Measured on an Apple M5 (10 cores, 16 GB), macOS, Go 1.26.10, with the
machine otherwise idle; medians of five runs:

```sh
go test -run '^$' -bench . -benchmem -count 5 .
```

| Benchmark | Time per op | Memory per op | Allocations per op |
|---|---|---|---|
| `Check`, 8 runes, `ru` + `en`, every category | 4.9 µs | 12.6 KiB | 90 |
| `Check`, 32 runes, `ru` + `en`, every category | 17.2 µs | 37.4 KiB | 107 |
| `Check`, 32 runes, 10 000 synthetic rules (`en` views) | 2.9 µs | 7.5 KiB | 23 |
| `Reload` of `ru` + `en` and a small source | 8.6 ms | 19.7 MiB | 133 443 |
| `SkeletonV1`, 32 runes | 2.3 µs | 396 B | 5 |

The `bench` directory is a separate module that compares the four libraries
on the same 16 English nicknames, clean and offensive (nickguard with the
`en` pack only, the others with their built-in English lists; one nickname
per op). The `bench` module needs Go 1.26 (go-away requires it); the library
itself needs Go 1.23:

```sh
cd bench && go test -run '^$' -bench . -benchmem -count 5
```

| Library | Time per op | Memory per op | Allocations per op |
|---|---|---|---|
| nickguard | 1.34 µs | 3.6 KiB | 23 |
| go-away | 1.58 µs | 8.3 KiB | 8 |
| go-profanity-out | 0.30 µs | 360 B | 5 |
| gosh-darnit | 0.42 µs | 476 B | 8 |

nickguard does more per nickname (several views, word boundaries on the
original characters, findings with spans), so the two leaner libraries are
faster; the figures say what that costs.

## License

MIT, see [LICENSE](LICENSE). The packs include third-party data and code
under their own licenses: the LDNOOBW Russian list (CC BY 4.0), djantimat
(MIT), censor-text/profanity-list (Unlicense), go-away, go-profanity-out and
gosh-darnit (MIT). The root package holds a snapshot of Unicode 15.0.0 data
for `SkeletonV1` (Unicode License V3). Notices and
attributions are in [NOTICE](NOTICE); every rule names its source in its
`source`, `source_url` and `attribution` fields.

## Changes in v0.1.1

- The Russian pack has a `mix` view for words that mix transliteration with
  lookalikes or with digits for Cyrillic letters (`hyi`, `mydak`, `pi3da`,
  `bl9t`, `бл9ть`, `4urka`); `xyi` and the Ukrainian `і` are read in `cyr`.
  A `ь` or `ъ` that a view drops no longer hides the end of a word.
- Number codes: a pattern made only of digits is matched as a whole number
  by a view of numbers (`ViewPolicy.Numbers`, the Russian `num` view) and no
  longer read as letters; a code without such a view, or with a mode other
  than `TOKEN` or `EXACT`, is dropped with a warning. The Russian pack blocks
  `228` (new category `drugs`, on by default) and `1488` (`hate_ethnic`).
  Ordinary nicknames with 228, such as `Lvl228`, are blocked; switch it off
  with `WithoutCategories("drugs")` or a row `228;OFF;TOKEN;;ru`.
- `ViewPolicy` has a new field, `Numbers`: unkeyed composite literals of it
  no longer compile.
- `Check` of 32 runes with both packs takes 17.2 µs instead of 11.0 µs (two
  more views); see Benchmarks.
- The Russian pack has 12 more rows, for `ебан`, `ёбаная`, `уебал`, the
  glued `сукабля` and spellings that no view reads: `yobaniy`, `yobany`,
  `sykinsyn`, `Py3da`, `py3dec`, `cyк4`, `myd4k`, `za1upa`.

## Changes in v0.1.2

- `form.Letters(alphabet)` (`form.disallowed_letter`) admits only the
  letters of the given alphabet, case ignored; `form.NoDigits()`
  (`form.digits`) forbids digits. Together they express "Russian letters
  and spaces"; `form.Default()` is unchanged.
- `nickguard.WithSplitWords()` lets `TOKEN`, `PREFIX` and `SUFFIX` rules
  match a word broken by separators anywhere (`ху й`, `sh_it`), not only
  letter by letter. Off by default: without it every decision is the same
  as in v0.1.1.
