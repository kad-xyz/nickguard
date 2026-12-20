# Rule format

This document describes how nickguard rules are written: the CSV file
format, the fields of a rule, how layers combine, and how to write patterns
that match what you mean and nothing else.

## The file

A rule file is CSV with `;` as the separator and a header row.

```csv
pattern;action;match;category;locale;source;source_url;attribution;severity
spamking;BLOCK;TOKEN;advertising;;own list;;;
casino;REVIEW;CONTAINS;advertising;;own list;;;
billing;RESERVED;EXACT;impersonation;en;own list;;;
dwarf;OFF;TOKEN;;en;;;;
```

- The header is required. Columns are found by name, in any order; names
  ignore case and surrounding spaces.
- Column names without a prefix are reserved for the format: a later
  version may add columns. Keep notes for people in columns whose name
  starts with `x_` (`x_note`, `x_ticket`); the parser ignores them. An
  unknown column without the prefix is ignored too for now, but do not rely
  on it.
- `pattern`, `action` and `match` are required columns; the rest are
  optional.
- A leading UTF-8 byte order mark is skipped.
- Values are trimmed. The pattern is lower-cased. Action and match names
  ignore case.
- Quotes follow CSV rules, and stray quotes inside a field are kept as text.
- Problems with the rows (an empty pattern, an unknown action or match
  mode, a bad severity) are reported together, each with its line number. A
  problem with the header (a missing required column, reported without a
  line number; a duplicate column) is reported before any row is read. A
  syntax error of the CSV reader itself stops parsing at the first one. A
  file with any error yields no rules; a source whose file fails keeps the
  rules of its last good load.

`rule.ParseCSV` reads this format and `rule.WriteCSV` writes it.

## Fields

| Column | Values | Meaning |
|---|---|---|
| `pattern` | text | the word to look for; see [Writing patterns](#writing-patterns) |
| `action` | `BLOCK`, `REVIEW`, `RESERVED`, `ALLOW`, `OFF`, `CANDIDATE` | what a match does |
| `match` | `EXACT`, `TOKEN`, `PREFIX`, `SUFFIX`, `CONTAINS` | where the pattern may stand |
| `category` | text, e.g. `profanity` | used by the category options; empty is allowed |
| `locale` | a pack name (`ru`, `en`) or empty | which views the rule is built into |
| `severity` | `0`..`3` or empty | 0 unset, 1 mild, 2 medium, 3 severe; informational |
| `source` | text | where the rule comes from |
| `source_url` | URL | link to the source |
| `attribution` | text | the notice the source's license asks for |

### Actions

| Action | Effect |
|---|---|
| `BLOCK` | the nickname is not allowed |
| `RESERVED` | a reserved name; also matched by lookalike key (see below) |
| `REVIEW` | the nickname is suspicious; a person decides |
| `ALLOW` | removes every match that lies entirely inside the span of this rule's match, whatever its pack, view or category |
| `OFF` | removes the rule with the same key from earlier layers |
| `CANDIDATE` | a draft: parsed and kept out of checks |

The decision is the strictest action found: `BLOCK` > `RESERVED` >
`REVIEW` > none.

`ALLOW` is the tool against false positives. `scunthorpe;ALLOW;CONTAINS`
removes a match of a `CONTAINS` rule for `cunt` inside `Scunthorpe`, but a
longer match that sticks out of the allowed span stays: an allowed `bass`
does not clear `dumbass`.

An allow match counts only where the allowed word really stands in the
nickname:

- **One piece.** The match must lie in one piece of the nickname, with no
  separator or invisible character inside. The English pack allows `mass`,
  yet `Tom_ass` is blocked by `ass`: the `m` of `Tom` and `ass` do not form
  the word `mass`.
- **No case change, unless it is a whole word.** A lower-to-upper case
  change inside an allow match means two words were glued, so the match
  counts only if the allowed word stands as a word of its own, with word
  boundaries on both edges. `TomAss` is blocked (`mass` would start inside
  `Tom`), while `MagnaCumLaude` (allowed `cumlaude`) and `PeaCock` (allowed
  `peacock`) pass.

So write an allow rule as the **whole ordinary word**, not as a fragment
that happens to cover the blocked part: `peacock`, not `acock`.

The flip side: when the whole allowed word stands alone, the library reads it
as one allowed word even if a capital inside splits it where a person sees
two words. `TheRapist` stands as the allowed `therapist`, so the match of
`rapist` inside it is removed; `BigCumBer` passes the same way. An allow rule
therefore also lets through the camelCase spelling that splits its word at
a bad place, as long as the whole word stands alone. Keep this in mind when
an allowed word contains a blocked one.

`CANDIDATE` lets a rule wait in the file until it is checked:
`nickguard dryrun` measures candidates as if they were `REVIEW`. Like any
rule, a candidate replaces an earlier rule with the same key, so a
candidate with the key of a built-in rule takes that rule out of checks.

### Match modes

| Mode | Matches | Example: pattern `cock` |
|---|---|---|
| `EXACT` | the whole nickname | `cock`, `c_o_c_k` |
| `TOKEN` | a whole word | also `big_cock`, `cock1`, `BigCock` |
| `PREFIX` | the start of a word | also `cockpit`, `cocktail` |
| `SUFFIX` | the end of a word | also `peacock`, `Hancock` |
| `CONTAINS` | anywhere | all of the above and `peacocks` |

The examples show why the mode matters: `cock` as `PREFIX` would block
`cocktail`, as `SUFFIX` `Hancock`, as `CONTAINS` both. Use `TOKEN` unless the pattern is a root that is
never part of an innocent word.

**Word boundaries.** Words are not split in advance. A match is checked at
its two edges, on the original characters. An edge is a boundary when:

- the character outside is missing or a separator;
- one side is a letter and the other a digit that is not read as a letter;
- a lower-case letter is followed by an upper-case one, on either edge
  (`BigCock`, `CockMaster`); an upper-case letter followed by a lower-case
  one is not a boundary (in `xXcockXx` the edge between `X` and `c` is
  none, so a `TOKEN` rule for `cock` does not match);
- the two letters belong to different alphabets (`superхуй`).

What is inside the match does not matter.

Digits and symbols that the view reads as letters (`1` as `i`, `0` as `o`,
`$` as `s`) are letters inside a match (`c0ck`). Outside it, the word goes
on only through digits that reach a real letter (`c1ass` is one word);
a symbol, a digit the view does not fold and the word digits `2`, `4` and
`8` end it (`shit4you`, `shit!you`). A match made only of digits is a
number, not a word, wherever it stands (`455`, `ivan_455`, `Max19455`); a
letter or a symbol in it makes it a word (`a55`, `@$$`).

**Separators inside a match.** `CONTAINS` and `EXACT` ignore separators.
`TOKEN`, `PREFIX` and `SUFFIX` cross them only in letter-by-letter spelling:
every piece between separators inside the match is one letter, where a piece
of one repeated letter counts as one letter. `c_o_c_k` and `a_ss` match a
whole-word rule; `as_s` and `pen_is_land` do not. A guard with
`nickguard.WithSplitWords()` drops this limit for every rule but `ALLOW`
and number codes: `sh_it` and `pen_is_land` match there too.

### Locale

A rule with locale `ru` is built only into the views of the `ru` pack, and
the same for `en`. A rule with an empty locale is built into every view of
every connected pack. A rule whose locale names a pack that is not connected
is dropped with a warning in `ReloadInfo.Warnings`.

Views can restrict what enters them. The Russian `lat` view, which
transliterates Cyrillic into Latin, and the `mix` view, which reads Latin
letters and digits as Cyrillic for spellings that mix transliteration with
lookalikes (`hyi`, `pi3da`), admit only `BLOCK`, `RESERVED` and `ALLOW`
rules, in any match mode, and `CONTAINS` rules only if the folded pattern
has at least 4 letters. This is a property of the rule: it is
checked against the action written in the rule, not against the action
`WithCategoryAction` gives it, which changes only what a match reports. A
Russian category softened to `REVIEW` keeps its Latin spellings, and a
`REVIEW` rule raised to `BLOCK` stays out of the `lat` and `mix` views.
`nickguard.WithViewPolicy` changes these limits.

A rule whose pattern is a number, made only of digits once separators are
removed, is a **number code**. It enters only the views whose policy has
`Numbers` set (the Russian `num` view, which keeps digits as they are) and
none of the letter views, where digits would fold into letters. A code
matches a whole number: no digit may stand next to it, every run of a
repeated digit must be as long as in the pattern. Separators may split it
only into groups of two digits or more, and only when no other group of
digits stands next to it across separators. With
`228;BLOCK;TOKEN;drugs;ru` and `1488;BLOCK;TOKEN;hate_ethnic;ru`, `ivan228`,
`228ivan`, `14_88` and `ivan_14_88` are caught, and `1228`, `2280`, `2228`,
`2.28`, `2_2_8` and the date `12.14.88` are other numbers. The rule that a
match made only of digits is a number (`455` is no `ass`) concerns letter
patterns and does not apply to codes. Only `TOKEN` and `EXACT` (the whole
nickname) keep the meaning of a whole number, so a code with `CONTAINS`,
`PREFIX` or `SUFFIX` is dropped with a warning. A code in packs without a
view of numbers (the English pack alone) enters no view and is dropped with
a warning too; so is any rule that every view's policy refuses. The
warnings come in `ReloadInfo.Warnings`, on the standard error of
`nickguard check` and as problems of `nickguard lint`. This changed in
v0.1.1: before, a pattern of digits was read as letters (`8008` caught
`boob`). To catch a word written in digits, write the word (`boob`): the
views read such spellings themselves where a letter is present (`b00b`).
`WithViewPolicy("ru", "num", ...)` without `Numbers: true` turns the view
into a letter view and switches the codes off.

## Layers

Rules come in layers: the built-in rules of each pack in the order of
`WithPacks`, then each source in the order of `WithSources`. Inside a layer,
rules are read top to bottom; a directory source reads its `*.csv` files in
name order as one layer.

A rule is identified by its key: locale, pattern and match mode. A later
rule with the same key replaces the earlier one, wherever it is. This is how
a service changes the built-in packs without a new release:

```csv
pattern;action;match;category;locale
dwarf;OFF;TOKEN;;en
bastard;REVIEW;TOKEN;profanity;en
```

The first line switches off the built-in English `dwarf` rule; the second
turns `bastard` from `BLOCK` into `REVIEW`. The key must match, including
the locale and the match mode; the case of the pattern and spaces around the
pattern and the locale do not matter, wherever the rule comes from (a file,
a table or Go code): `nickguard check --json <nickname>`
prints the pattern, match mode and locale of every rule that fired.

To switch off a whole category rather than single rules, use the category
options of the guard (`WithoutCategories`, `WithCategoryAction`).

## Writing patterns

The pattern goes through the same normalization as every nickname, view by
view: NFKC, removal of invisible characters, lower case, removal of
diacritics (letters of the pack alphabet keep theirs, so Russian `й` stays
`й`), the pack's own folds (`ё` to `е`, Ukrainian `і` to `и`), the view table, collapsing of
repeats and removal of separators. Because of that:

- **Write the plain word.** Do not add disguised spellings: `fuck` already
  catches `fuсk` with a Cyrillic `с`, `f.u.c.k`, `FUUUCK` and `ｆｕｃｋ`;
  `хуй` already catches `xyй` and, in the `lat` view, `huy` and `khui`,
  and in the `mix` view `hyi`.
- **Write the word without spaces and punctuation.** Separators are removed
  from the pattern.
- **Repeated letters count.** Runs are collapsed, but a match needs at least
  as many letters in each run as the pattern has: `ass` does not match `as`.
  Write the shortest real spelling.
- **One letter is not a pattern.** A pattern that folds to nothing, or to a
  single letter with `CONTAINS`, `PREFIX` or `SUFFIX`, is dropped with a
  warning.
- **Prefer `TOKEN`.** Reach for `PREFIX`, `SUFFIX` or `CONTAINS` only for a
  root that is never part of an ordinary word, and check it with
  `nickguard dryrun` on a list of real nicknames first. The English pack
  keeps almost every word whole-word for this reason, so `xbitchx` or
  `myshitname` pass. A service that wants them caught can add a stricter
  rule with the same pattern and its own key:

  ```csv
  pattern;action;match;category;locale
  shit;BLOCK;CONTAINS;profanity;en
  ```

  With it `myshitname` is blocked; so is every ordinary word that contains
  the pattern, which for short patterns is many (`Dikshit` and `Harshit`
  here; `Scunthorpe`, `SmartAssistant` and `DebtCheck` are why the pack
  does not do this in general).
- **Add `ALLOW` rules** for ordinary words that contain a blocked root,
  rather than weakening the blocking rule.
- **Masked letters need no rules.** A `*` or `?` inside a word of a nickname
  stands for one letter of any `BLOCK` pattern of at least 4 letters, as long
  as at most half of the letters are masked and the masks are strictly
  inside the word.

`RESERVED` rules are also compared by lookalike key: the `SkeletonV1` key of
the whole nickname is compared with the key of the pattern. `support` as
`RESERVED` therefore also catches `Supp0rt` and `s.u.p.p.o.r.t`, whatever
the match mode.

## Word lists

For a plain list of words, `rule.FromWords` turns each entry into a rule,
setting the match mode by its asterisks: `word` is `TOKEN`, `*word*` is
`CONTAINS`, `word*` is `PREFIX` and `*word` is `SUFFIX`. All other fields
come from the defaults given.

```go
rules := rule.FromWords(
	[]string{"spamking", "*casino*", "promo*", "*shop"},
	rule.Rule{Action: rule.Review, Category: "advertising"},
)
for _, r := range rules {
	fmt.Println(r.Pattern, r.Match, r.Action)
}
// spamking TOKEN REVIEW
// casino CONTAINS REVIEW
// promo PREFIX REVIEW
// shop SUFFIX REVIEW
```

## Postgres

The Postgres source reads the same fields from a table (see
`source/postgres/migrations/001_init.sql` or `postgres.MigrationSQL`):
`pattern`, `action`, `match`, `category`, `locale`, `severity`, `source`,
`source_url`, `attribution`, plus `enabled` and `updated_at`. Only rows with
`enabled` set are loaded, in `id` order. The pair `(locale, pattern, match)`
is unique, as the key of a rule. The schema's `CHECK` constraints refuse a
row with an unknown action or match mode or a severity out of range; names
are read in any case, with spaces around them. In a table made without
those constraints such a row fails the whole load with an error that names
the row; the source then keeps its last good rules.

## Checking a rule file

```sh
nickguard lint rules.csv
nickguard dryrun --rules rules.csv --nicks nicknames.txt
```

`lint` reports parse errors, duplicate keys, patterns that change on
normalization, patterns that fold to nothing or one letter, rules that do
not match their own pattern, rules covered by a broader rule and unknown
locales. `dryrun` shows how many nicknames of a list each rule would hit,
the broadest rules first.

## Limitations

- **Matching.** Covered: visual lookalikes, transliteration (Russian pack,
  digits included: `p1zda`, `pid0r`), spellings that mix the two or use
  digits for Cyrillic letters (`hyi`, `pi3da`, `bl9t`, `бл9ть`), repeated
  letters, separators inside a word in letter-by-letter spelling, invisible
  characters and combining marks, camelCase boundaries. For whole-word rules `s_h_i_t`, `a_s_s` and
  `a_ss` are caught; `sh_it` and `as_s` are not. An upper-case letter
  followed by a lower-case one is no boundary: `xXshitXx` passes,
  `xX_shit_Xx` is caught. There is no morphology: list the forms you need,
  or use a root with `PREFIX` where that is safe.
- **Digits.** A digit that reads as a letter and reaches a real letter
  continues the word, so `sHit1you`, `ass1a`, `my4ss` and `d1ck5ucker`
  pass. A word that needs a third reading passes: the Russian `mix` view
  reads `4` as `ч`, `c` as `с`, `y` as `у` and `1` as `и`, so `mydac`
  passes. The common words of this kind have rows of their own (`сукч` for
  `cyк4` and `syk4`, `мудчк` for `myd4k`, `пузда` for `Py3da`, `заиупа` for
  `za1upa`, `yobaniy`, `sykinsyn`); add a row for any other. A `ь` or
  `ъ` that a view drops does not end the word after it (`сукаь` is caught)
  but hides the start of the word before it (`ьсука`, `ъхуй` pass). The English pack
  does not fold `v` to `u` or `ph` to `f` (`fvck`, `phuck` pass).
- **Masked letters.** One `*` or `?` is exactly one letter; only `BLOCK`
  rules; patterns of at least 4 letters; at most half of the letters masked;
  masks only strictly inside the word (`fuc*`, `*uck` are not caught); a
  doubled letter cannot be masked (`a**hole` is not caught); a work budget
  limits the search in very long nicknames.
- **Allow rules.** Valid only inside one piece of the nickname (`Tom_ass`
  is blocked although `mass` is allowed); a case change inside invalidates
  the match unless the allowed word stands as a whole word (`TomAss` is
  blocked, `MagnaCumLaude` and `PeaCock` pass); a whole allowed word that
  stands alone counts as one allowed word even with a capital inside where a
  person sees two words (`TheRapist`, `BigCumBer` pass).
- **English pack.** 644 rules from three MIT libraries and the project;
  its 16 reserved service names (`admin`, `support`, `moderator`...) match
  the whole nickname only, so `Admin2024` passes.
  Mild words and words that are also ordinary words or names are `REVIEW`,
  not `BLOCK`. Only 13 words are matched inside glued lower-case text and
  across separators: 12 long words that pass a mechanical rule
  (`motherfucker`, `sonofabitch`, `pornography` and a few more) and `fuck`
  by decision (`fuckyou`, `xXfuckXx`, `fu_ck` are blocked, and so are
  `Fuckel` and `ChefUckermark`); every other word is whole-word, so
  `xbitchx` passes.
- **Known false positives.** `assess` (repeat collapsing reads it as
  `asses`), `a552` (`5` reads as `s` next to a real letter), `boot` (the
  reserved `bot` and `бот`), and Latin words that are
  exact transliterations of Russian obscenities (`huevo`, `suka`, `debil`,
  `Hui`, `Huy`, `Li_Hui`, `manda`; with `y` read as `у`: `Eby`, `Hyett`,
  `Hyi`, `MyDacha`, and with `c` read as `с`: `Cuka`/`Čuka`, `Suyka`;
  `Hyek`, `Ebyt`; the surnames `Eban` and `Puzda`). Lift the latter with an allow rule for
  the `en` locale only (`hui;ALLOW;TOKEN;;en`): with an empty locale the
  allow rule enters the Russian views too and lifts the Cyrillic word.
- **Number codes.** Only in packs with a view of number codes (the Russian
  pack); ASCII digits and those NFKC turns into them (`２２８`), not other
  scripts' digits (`٢٢٨`); a split code counts only as two-digit groups
  standing alone (`14_88`, not `2.28` or `12.14.88`), while a contiguous one
  keeps the simple rule, so the `228` of `+7-999-228-14-88`, `v1.228.0`,
  `228.5` and the `1488` of `1488-1` are caught; only `TOKEN` and `EXACT`.
- **Russian pack.** 1437 rules from LDNOOBW (CC BY 4.0), djantimat (MIT),
  censor-text/profanity-list (Unlicense) and the project's own list. No
  political content.
- **Lookalike key.** Only visual twins, no replacements by meaning; the key
  never changes after release; it ignores case, so `вова` and `boba`
  collide, `ь` and `в` read as `b` and `г` as `r`; characters added to
  Unicode after 15.0 are ignored; `RESERVED` rules are compared by key for
  nicknames of up to 256 runes.
- **Hot reload.** Rules are swapped atomically; a failing source keeps its
  last good rules; the `OnReload` handler runs under the reload lock and
  must not block or call `Reload`.
