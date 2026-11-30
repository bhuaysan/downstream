# Search syntax

Everything goes into the one search field. This file defines the grammar the daemon's parser (`internal/search`, `Parse`) implements. The UI only colours and completes the text (`web/src/pages/search/queryText.ts`); the daemon is the authority and reports what it could not use as `problems[]` (see `docs/api.md`, Search).

How a parsed query is turned into Newznab requests, and how results are matched and ranked, is in [search.md](search.md).

## Overview

| Part | Example | Meaning |
|---|---|---|
| Word | `expanse` | The title contains this word |
| Phrase | `"the expanse"` | The title contains these words, next to each other, in this order |
| Exclude | `-hevc`, `-"cam rip"` | The title does not contain this word or phrase |
| Season and episode | `s02e05`, `s02` | Season 2 episode 5; or all of season 2 |
| `size:` | `size:>2gb`, `size:1gb-4gb` | Size range |
| `age:` | `age:<7d`, `age:1d-7d` | Age range (time since posting) |
| `cat:` | `cat:tv`, `cat:uhd`, `cat:5040`, `cat:movies` | Category |
| `res:` | `res:1080p`, `res:4k` | Resolution |
| `source:` | `source:bluray` | Source (BluRay, WEB-DL, …) |
| `codec:` | `codec:x265` | Video codec |
| `hdr:` | `hdr:dv` | HDR format |
| `audio:` | `audio:atmos` | Audio format |
| `group:` | `group:NTb` | Release group |
| `indexer:` | `indexer:kestrel` | Only ask this indexer |
| `season:` | `season:2` | Season number |
| `ep:` | `ep:5` | Episode number |
| `imdb:` | `imdb:tt3230854` | IMDb id |
| `year:` | `year:2017` | Release year |

`source:`, `hdr:` and `audio:` go beyond the operator list in the roadmap. The UI offers them in operator completion and facets, so the parser supports them too.

All parts combine with AND. Several **positive** values of the same value operator (`res`, `source`, `codec`, `hdr`, `audio`, `group`, `cat`, `indexer`) combine with OR, whether they are written as a list (`res:1080p,2160p`) or repeated (`res:1080p res:2160p`): picking two facet values of one kind adds two operators, and the user means "either".

## Tokenization

The parser walks the query once, left to right, and produces tokens. Offsets are kept for problems.

1. **Whitespace** (Unicode `White_Space`) separates tokens. Leading, trailing and repeated whitespace is ignored.
2. A token that starts with `-` followed by at least one more character is **negated**. The `-` is removed and the rest is read by rules 3–5. A lone `-` is ignored.
3. A token that starts with `"` is a **phrase**: it runs to the next `"`, whitespace included. A missing closing quote makes the phrase run to the end of the query and adds the problem `Missing closing quote.` (the phrase is still used). Text glued to the closing quote (`"a b"c`) starts a new token.
4. A token of the form `name:value`, where `name` is one or more ASCII letters, is an **operator** when `name` (case-insensitive) is one of the operators above.
   - The value may be quoted: `group:"Some Group"` reads to the next `"` like a phrase (rule 3, same problem when unterminated).
   - An empty value (`res:` at the end, or followed by whitespace) adds the problem `res: needs a value, like res:1080p.` (the example is the operator's example from the table above) and the token is dropped.
   - When `name` is not a known operator, the whole token is free text and the problem `"name" is not an operator. Searching for it as text.` is added (`name` lowercased). This keeps titles like `Mission:Impossible` searchable.
5. A token that matches `s<season>` or `s<season>e<episode>` (case-insensitive, season 1–4 digits, episode 1–4 digits, nothing else in the token) is a **season/episode** marker. `s02e05`, `S2E5` and `s2024e131` are markers; `s02e05e06` and `s02-e05` are free text.
6. Everything else is a **word**.

Words, phrases and free-text fallbacks are **normalized** into title tokens. First, every apostrophe (U+0027 `'` or U+2019 `’`) that has a letter or decimal digit on both sides is removed, so `grey's` and `Greys` are the same word; `Don't` becomes `dont`. Any other apostrophe, such as one at the start or end of a word or a lone one, is a separator like other punctuation. Then the text is lowercased rune by rune (Go `unicode.ToLower`) and split at every character that is not a letter (`unicode.IsLetter`) or decimal digit (`unicode.IsDigit`). `spider-man` becomes the two tokens `spider man`, and because they came from one query token they must appear next to each other in that order, like a phrase. The same apostrophe removal applies to the title when the local filter reads it, and to the title words of a release name (search.md, rule 8 of the release parser). The Newznab `q` parameter gets the normalized words, so `grey's` is sent as `greys`. A word that has no letters or digits left (`--`, `!!`) is dropped without a problem.

Diacritics are not folded (`amélie` does not match `Amelie`). Release names are almost always ASCII; revisit if it matters.

## Problems and offsets

A problem is `{start, end, message}`. `start` and `end` are offsets into the query in **UTF-16 code units**, `end` exclusive, as JavaScript string indices count them. The Go parser works on bytes and converts (a rune above U+FFFF counts 2). Problems are sorted by `start`.

- The span covers the token that has the problem, from its first character (including a leading `-`) to its last, and the free text is the whole token (rows 42, 46). Only for a bad item in a real list (`res:1080p,999p`, a comma present) the span and the free text cover just that item (`999p`).
- **A part with a problem counts as free text** (docs/api.md): its text, without a leading `-`, is normalized like a word (rule 6) and added to the positive words. So `size:2` searches for the words `size` and `2` and usually finds nothing, which is what the user sees together with the underline. A negated bad part becomes an excluded word instead.
- Exceptions, where the part is dropped instead: an empty value (nothing to search for), a value that conflicts with an earlier one (the earlier one stays), and the "missing closing quote" problem (the phrase is used as written).
- The search runs whatever the problems are. A query whose parts were all dropped (`res:`) still runs and asks each indexer for its newest releases. An empty or whitespace-only query never reaches the parser: the API answers 400 (docs/api.md). `Parse` still handles it (row 61).

Messages are plain sentences for the UI, shown as they are. The messages below are the contract; tests compare them exactly.

## Operators

`opnorm(x)` below means: lowercase, then keep only letters, digits and `+`. Values are compared after `opnorm` on both sides, so `source:WEB-DL`, `source:web-dl` and `source:webdl` are the same.

In the value tables, the **first** accepted spelling is the canonical operator spelling: facets emit exactly it (`source:web-dl`, `codec:h265`, `audio:dts-hd`), and tests compare it as text. The other spellings are matched after `opnorm`.

Negation per operator:

| Operator | `-op:` allowed | Meaning when negated |
|---|---|---|
| `res`, `source`, `codec`, `hdr`, `audio`, `group` | yes | Leave out results whose parsed value is one of these |
| `cat` | yes | Leave out results in these categories (local only) |
| `indexer` | yes | Do not ask these indexers |
| `size`, `age` | no | Use `<` or `>` instead |
| `season`, `ep`, `imdb`, `year`, `sXXeYY` | no | |

A negated operator that does not allow it adds `size: cannot be negated. Use size:< or size:> instead.` (for `size`/`age`) or `season: cannot be negated.` (others; for a marker: `s02e05 cannot be negated.`) and counts as free text (excluded word).

### `size:`

```
size:<N   size:<=N   size:>N   size:>=N   size:N-M
```

- `N` is a decimal number (`2`, `1.5`, `.5` is not valid) followed by a unit, case-insensitive: `b`, `k`/`kb`, `m`/`mb`, `g`/`gb`, `t`/`tb`. Units are binary: `1gb` = 1024³ bytes. The UI's size buckets use the same factor.
- `<` and `>` are strict, `<=` and `>=` and the range `N-M` are inclusive. The result is a byte range; a fractional bound is rounded down for a lower bound, up for an upper bound.
- Problems:
  - No unit or not a number (`size:2`, `size:abc`): `size: needs a number with a unit, like 2GB.`
  - A bare value without `<`, `>` or a range (`size:4gb`): `size: needs <, > or a range, like size:>2gb or size:1gb-4gb.`
  - A range whose start is above its end: `size: the first number must be the smaller one.`
- Several `size:` parts narrow each other (AND, like `age:`; repeats of `season`, `ep`, `imdb` and `year` conflict instead, see below): `size:>1gb size:<4gb` is 1–4 GB. An empty intersection is not a problem; it simply finds nothing.
- Newznab has no size parameter: always filtered locally.

### `age:`

```
age:<N   age:<=N   age:>N   age:>=N   age:N-M
```

- `N` is a whole number followed by a unit: `h` (hour), `d` (day), `w` (7 days), `m` (30 days), `y` (365 days). `age:<7d` means posted less than 7 days ago; `age:>30d` means older than 30 days.
- Problems mirror `size:`: `age: needs a number with a unit, like 7d.`, `age: needs <, > or a range, like age:<7d or age:1d-7d.`, `age: the first number must be the smaller one.` Repeats narrow each other like `size:`.
- Mapping: an upper age limit (`<`, `<=`, the end of a range) is sent as Newznab `maxage` in whole days, rounded up, and also filtered locally. A lower limit is local only. `Query.Age` is in seconds; the local filter compares whole seconds. Age is measured from the result's post date (search.md, "Dedupe": the earliest post date of the sources).

### `cat:`

Comma lists and repeats are OR. Each value is resolved in this order:

1. **All digits:** a Newznab category id (`cat:5040`). A parent id also matches its subcategories (`cat:5000` matches 5040).
2. **A Downstream category** whose `opnorm(name)` equals `opnorm(value)` (`cat:tv` for a category named "TV", `cat:moviesuhd` for "Movies UHD"). The user's own categories win over the aliases below; the facet "Category" lists Downstream categories and emits `cat:<opnorm(name)>`.
3. **An alias:**

| Alias | Newznab ids |
|---|---|
| `movies`, `movie` | 2000 |
| `tv` | 5000 |
| `uhd`, `4k` | 2045, 5045 |
| `hd` | 2040, 5040 |
| `sd` | 2030, 5030 |
| `anime` | 5070 |
| `music`, `audio` | 3000 |
| `audiobook`, `audiobooks` | 3030 |
| `books`, `ebook`, `ebooks` | 7000 |
| `pc`, `software` | 4000 |
| `console`, `games` | 1000 |
| `xxx` | 6000 |
| `other` | 8000 |

Unknown value: `"foo" is not a category. Try cat:movies, cat:tv or a category from Settings.` (free text).

Mapping:
- Newznab ids and aliases: sent as the `cat` parameter (comma list), keeping only ids that appear in that indexer's caps tree as a category or subcategory (`indexer.Caps.HasCategory`). If one of the positive values keeps no id in caps (or is a Downstream category without `indexerCategories`), `cat` is not sent to that indexer and the filter works locally only (search.md, "Planning", rule 4).
- A Downstream category: its `indexerCategories` are sent like ids. Locally a result matches when its `suggestedCategory` is that category (search.md, "Suggested category"). A category without `indexerCategories` (Default) filters locally only.
- Locally, a result matches Newznab ids when any of its Newznab category ids (from any source) equals one of the ids or is a subcategory of one (same thousand, parent id ends in `000`).
- `-cat:` is local only.

### `res:`

Values (and operator spellings): `480p`, `576p`, `720p`, `1080p`, `2160p`. Other accepted spellings: with or without `p` (`1080`), `4k` and `uhd` for `2160p`, `sd` for `480p,576p`. Unknown: `"999p" is not a resolution. Use 480p, 576p, 720p, 1080p or 2160p.`

### `source:`

| Value (as shown) | Accepted after `opnorm` |
|---|---|
| Remux | `remux` |
| BluRay | `bluray`, `bdrip`, `brrip`, `bd` |
| WEB-DL | `web-dl`, `webdl`, `web` |
| WEBRip | `webrip` |
| HDTV | `hdtv` |
| DVDRip | `dvdrip` |
| DVD | `dvd`, `dvdr` |

Unknown: `"foo" is not a source. Use remux, bluray, web-dl, webrip, hdtv, dvdrip or dvd.`

### `codec:`

| Value (as shown) | Accepted after `opnorm` |
|---|---|
| H.264 | `h264`, `x264`, `avc` |
| H.265 | `h265`, `x265`, `hevc` |
| AV1 | `av1` |
| XviD | `xvid` |
| MPEG-2 | `mpeg2` |
| VC-1 | `vc1` |

Unknown: `"foo" is not a codec. Use x264, x265, av1, xvid, mpeg2 or vc1.`

### `hdr:`

| Value (as shown) | Accepted after `opnorm` |
|---|---|
| DV | `dv`, `dovi`, `dolbyvision` |
| HDR10+ | `hdr10+`, `hdr10plus` |
| HDR10 | `hdr10` |
| HDR | `hdr` (an unspecified HDR tag in the name) |
| HLG | `hlg` |

A release can carry several (`DV HDR10`); it matches when any of them is listed. Unknown: `"foo" is not an HDR format. Use dv, hdr10+, hdr10, hdr or hlg.`

### `audio:`

| Value (as shown) | Accepted after `opnorm` |
|---|---|
| AAC | `aac` |
| AC3 | `ac3`, `dd` |
| EAC3 | `eac3`, `ddp`, `dd+` |
| DTS | `dts` |
| DTS-HD MA | `dts-hd`, `dtshdma`, `dtsma` |
| DTS:X | `dtsx` |
| TrueHD | `truehd` |
| Atmos | `atmos` |
| FLAC | `flac` |
| Opus | `opus` |
| MP3 | `mp3` |

A release can carry several (`TrueHD Atmos`); it matches when any of them is listed. Unknown: `"foo" is not an audio format. Use aac, ac3, eac3, dts, dts-hd, truehd, atmos, flac, opus or mp3.`

### `group:`

Any non-empty value. Matches when `opnorm(value)` equals `opnorm` of the parsed release group. Local only. Results without a parsed group never match a positive `group:` and always pass a negated one.

### `indexer:`

Matches an enabled indexer by id or by `opnorm(name)`. The search asks only the indexers that match (positive) or all enabled indexers except the matching ones (negated). Unknown: `"foo" is not an enabled indexer.` (free text). Results are not filtered further: every source of a result comes from an asked indexer.

### `sXXeYY`, `season:`, `ep:`

- `s02` sets season 2. `s02e05` sets season 2 and episode 5.
- `season:N` and `ep:N` take a whole number (`season:0` is specials). Not a number: `season: needs a number, like season:2.` / `ep: needs a number, like ep:5.`
- A second value for the same field that differs from the first (`s02 season:3`, `ep:5 ep:6`) adds `season: is already set to 2.` / `ep: is already set to 5.` on the later part, which is dropped. Equal repeats are fine.
- `ep:` without a season is allowed and matches by episode only.
- Mapping (the same rule as search.md, "Planning"): with a season or episode set, `tvsearch` is used when caps list `tv-search` as available, else `search`. `season` is sent when the function is `tvsearch`, caps list `season` and the season is not 0; `ep` likewise, and only together with `season`. Whenever the season (or the episode, with a season set) is not sent as a parameter, the marker text (`S02E05`, `S02`, `S00E01`, two-digit padded) is appended to `q`. When `season` is sent but `ep` is not, the full marker (`S02E05`) is appended. When `imdbid` is sent, `q` (marker included) is not. An `ep:` without a season is never sent and is filtered locally only. Always filtered locally too: a result matches when its parsed season equals the season and, if an episode is set, its parsed episode equals the episode. A season pack (`S02` with no episode in the name) matches a season-only query but not a query with an episode.

### `imdb:`

`imdb:tt1234567` or `imdb:1234567`, 7 or 8 digits. Not valid: `imdb: needs an IMDb id, like imdb:tt3230854.` A second, different value: `imdb: is already set to tt3230854.`

Mapping (the same rule as search.md, "Planning"): sent as `imdbid` (digits, without `tt`) using `movie` when the query has **no** season/episode and caps list `movie-search` with `imdbid`, or using `tvsearch` when the query **has** a season/episode and caps list `tv-search` with `imdbid`. No other combination sends `imdbid`. When the id is sent, `q` is not sent; the words still filter locally. An indexer that cannot take `imdbid` is asked with the words as `q`, or, when the query has no words, not asked at all and reported as failed with `<Indexer> cannot search by IMDb id.` Locally, a result is dropped when its sources carry `imdb` attributes and none of them equals the id (compared without leading zeros); results with a matching source, or without the attribute, pass.

### `year:`

`year:2017`, four digits from 1900 to 2099 (a fixed bound, so parsing needs no clock). Not valid: `year: needs a year, like year:2017.` A second, different value: `year: is already set to 2017.` Local only: a result matches when its parsed year equals it; results without a parsed year do not match. A bare `2017` in the query is a plain word, not a year filter.

### Edge cases

Decisions for cases the rules above leave open. Tests pin them.

- **Order of checks** for an operator token: unknown name (free text) → empty value (dropped) → negation not allowed (excluded word) → the value itself. So `-size:` gets only the empty-value problem and `-size:abc` only the negation problem.
- **Operator names in messages** are lowercased (`RES:` → `res: needs a value, like res:1080p.`). The example in an empty-value message is the first example of that operator in the overview table (`size:>2gb`, `age:<7d`, `cat:tv`, `res:1080p`, `source:bluray`, `codec:x265`, `hdr:dv`, `audio:atmos`, `group:NTb`, `indexer:kestrel`, `season:2`, `ep:5`, `imdb:tt3230854`, `year:2017`).
- **Values in messages** are quoted as typed (case kept, without the surrounding quotes of a quoted value): `res:999P` → `"999P" is not a resolution. …`. A negated marker is named as typed: `-S02E05` → `S02E05 cannot be negated.`
- **Operator form:** the name is everything before the first `:`. `a:b:c` is the operator `a` with the value `b:c`; `12:30` (name not letters) is a word. The value of an unknown operator is never read as quoted: its token ends at the next whitespace, so `foo:"a b"` is the free text `foo:"a` (problem on that span) followed by the word `b"`. A `"` is special only at the start of a token or of an operator value; inside a word (`foo"bar`) it is an ordinary character.
- **Lists:** only an unquoted value of a list operator (`res`, `source`, `codec`, `hdr`, `audio`, `group`, `cat`, `indexer`) is split at `,`. Empty items (`res:1080p,`, `res:1080p,,720p`) are skipped without a problem; a value with no non-empty item (`res:,`) is an empty value. A quoted value is one item (`group:"A, B"`). Other operators do not split (`size:1gb,2gb` is not a number).
- **Duplicates:** values are kept once per include and exclude list, in first-seen order (`res:1080p res:1080` is one `1080p`; `res:sd` adds `480p` then `576p`). `cat:` values are one `CategoryValue` per written value (`cat:uhd,5040` is two), and equal ones are kept once. Free-text terms are not deduplicated. The same value in the include and the exclude list is not a problem.
- **Quotes:** an empty phrase (`""`, `-""`) is dropped without a problem. A quoted operator value with only whitespace (`size:" "`) is an empty value. An unterminated quote (`"`, `res:"`) reports `Missing closing quote.` with a span to the end of the query (trailing whitespace included); if the value is then empty, the empty-value problem is reported as well, on the same span.
- **`group:`** with a value whose `opnorm` is empty (`group:---`) is an empty value. In a list, such an item is skipped like an empty one (`group:ntb,---` is `ntb`, no problem).
- **`size:`** numbers are `digits` or `digits.digits` with a unit right after (`2gb`, `1.5GB`; not `.5gb`, `2.gb`, `2 gb`). Both ends of a range need a unit (`size:1-4gb` is not a number); the range is split at the first `-`. Arithmetic is exact: a lower bound is the byte value rounded down (`>N` then adds one), an upper bound is rounded up (`<N` then subtracts one); `size:>1.1k` is min 1127, `size:<1.1k` max 1126. The start-above-end check compares the exact values. A value above the int64 range is not a number.
- **`age:`** units are case-insensitive (`7D`). `<N` is max `N−1` seconds, `>N` is min `N+1`. Values above the int64 range are not a number.
- **`season:` and `ep:`** take 1–4 digits (0–9999), like the marker. A marker is applied whole or not at all: when its season or episode conflicts, the marker is dropped with the season message (or the episode message when only the episode conflicts). Conflict messages print plain numbers (`season: is already set to 2.`), `imdb` as `tt` + digits, `year` as four digits.
- **`imdb:`** accepts `tt` in any case. `IMDbID` keeps leading zeros (`tt0111161` → `0111161`).
- **`cat:`** an all-digits value of 1–9 digits is a Newznab id; longer is unknown. A Downstream category matches only when `opnorm(value)` is not empty; the first category in `Env` order wins. `CategoryValue.Name` is the category's name as stored, `IDs` a copy of its `IndexerCategories`.
- **`indexer:`** matches when the value equals an indexer's id exactly or `opnorm(value)` (non-empty) equals `opnorm(name)`. `Values` holds ids, kept once.
- **Problem order:** by `start`; problems with the same `start` keep query order.
- **Negation messages:** `age:` mirrors `size:` (`age: cannot be negated. Use age:< or age:> instead.`). A negated unknown operator (`-foo:bar`) is the unknown-operator problem with the span from the `-`, and its text becomes an excluded word.
- **`size:>`, `size:<=`, `age:<`** (a comparison with nothing after it) is not a number (`size: needs a number with a unit, like 2GB.`), not an empty value. A strict bound that would overflow int64 is not a number either. Leading zeros are fine (`size:>=007mb`).
- **Several problems on one token** (`res:"`) are listed in the order they are found: the quote problem first.
- **Combining marks** are neither letters nor digits, so a decomposed `é` (`e` + U+0301) splits the word. Queries typed in a browser are normally precomposed; revisit with diacritic folding.
- **Invalid UTF-8** cannot come from the API (JSON decoding replaces it), but `Parse` must not panic on it: each invalid byte counts as one UTF-16 unit and, like U+FFFD, is neither a letter nor a digit.

## Free text mapping

- The positive words and phrases are sent as `q`, joined by spaces, in query order (phrases without quotes). Excluded words are never sent; Newznab has no standard exclude syntax.
- Locally, the title is normalized like the query (rule 6) into a token list. Every positive word must be one of the tokens; every phrase (and every multi-token word like `spider-man`) must appear as consecutive tokens; no excluded word or phrase may appear.

## Results with missing values

A result whose title or attributes do not give a value is treated as "unknown", and unknown never satisfies a filter that asks for a value:

- `size:` fails for a result without a size; `age:` fails for a result without a post date. A post date in the future counts as age 0.
- `res:`, `source:`, `codec:`, `hdr:`, `audio:` and `group:`: a result without a parsed value fails a positive filter and passes a negated one.
- `season:`, `ep:` and `year:` fail when the release name has no such value.
- `imdb:` is the exception: a result whose sources carry no `imdb` attribute passes (see `imdb:` above).

## Examples

These rows are meant to become table-driven tests (`Parse`). Offsets are UTF-16. "Words" lists positive terms; a phrase is in quotes. Fields not mentioned are empty. Free text that came from one query token and splits into several title tokens (`size:2` → `size 2`) is always one consecutive term, like `spider-man` in row 8, even where the table lists its words.

| # | Query | Result | Problems |
|---|---|---|---|
| 1 | `the expanse` | words `the`, `expanse` | – |
| 2 | `  The   EXPANSE ` | words `the`, `expanse` | – |
| 3 | `"the expanse"` | phrase `the expanse` | – |
| 4 | `"the expanse` | phrase `the expanse` | 0–12 `Missing closing quote.` |
| 5 | `-hevc` | exclude `hevc` | – |
| 6 | `-"cam rip"` | exclude phrase `cam rip` | – |
| 7 | `-` | nothing | – |
| 8 | `spider-man` | phrase-like `spider man` | – |
| 9 | `s02e05` | season 2, episode 5 | – |
| 10 | `S2` | season 2 | – |
| 11 | `s02e05e06` | words `s02e05e06` | – |
| 12 | `size:>2gb` | size min 2147483649 | – |
| 13 | `size:>=2gb` | size min 2147483648 | – |
| 14 | `size:1gb-4gb` | size 1073741824–4294967296 | – |
| 15 | `size:1.5GB-2g` | size 1610612736–2147483648 | – |
| 16 | `size:2` | words `size`, `2` | 0–6 `size: needs a number with a unit, like 2GB.` |
| 17 | `size:4gb` | words `size`, `4gb` | 0–8 `size: needs <, > or a range, like size:>2gb or size:1gb-4gb.` |
| 18 | `size:4gb-1gb` | words `size`, `4gb`, `1gb` (phrase-like) | 0–12 `size: the first number must be the smaller one.` |
| 19 | `size:>1gb size:<4gb` | size 1073741825–4294967295 | – |
| 20 | `-size:>2gb` | exclude `size 2gb` | 0–10 `size: cannot be negated. Use size:< or size:> instead.` |
| 21 | `age:<7d` | age max 7 days (exclusive), `maxage=7` | – |
| 22 | `age:<36h` | age max 36 h, `maxage=2` | – |
| 23 | `age:1d-1w` | age 1–7 days | – |
| 24 | `age:7` | words `age`, `7` | 0–5 `age: needs a number with a unit, like 7d.` |
| 25 | `res:1080p` | res `1080p` | – |
| 26 | `res:1080p,2160p` | res `1080p` or `2160p` | – |
| 27 | `res:1080p res:4k` | res `1080p` or `2160p` | – |
| 28 | `RES:720` | res `720p` | – |
| 29 | `res:1080p,999p` | res `1080p`; words `999p` | 10–14 `"999p" is not a resolution. Use 480p, 576p, 720p, 1080p or 2160p.` |
| 30 | `-res:720p` | exclude res `720p` | – |
| 31 | `res:` | nothing | 0–4 `res: needs a value, like res:1080p.` |
| 32 | `source:WEB-DL` | source `WEB-DL` | – |
| 33 | `codec:hevc` | codec `H.265` | – |
| 34 | `-codec:x264` | exclude codec `H.264` | – |
| 35 | `hdr:dovi,hdr10+` | hdr `DV` or `HDR10+` | – |
| 36 | `audio:dd+` | audio `EAC3` | – |
| 37 | `group:NTb` | group `ntb` | – |
| 38 | `group:"Some Group"` | group `somegroup` | – |
| 39 | `cat:tv` (no Downstream category "TV") | cat ids 5000 | – |
| 40 | `cat:tv` (Downstream category "TV" with ids 5000) | cat Downstream "TV" | – |
| 41 | `cat:uhd,5040` | cat ids 2045, 5045, 5040 | – |
| 42 | `cat:foo` | words `cat`, `foo` | 0–7 `"foo" is not a category. Try cat:movies, cat:tv or a category from Settings.` |
| 43 | `-cat:xxx` | exclude cat ids 6000 | – |
| 44 | `indexer:kestrel` (enabled "Kestrel") | indexers: only Kestrel | – |
| 45 | `-indexer:kestrel` | indexers: all but Kestrel | – |
| 46 | `indexer:nope` | words `indexer`, `nope` | 0–12 `"nope" is not an enabled indexer.` |
| 47 | `season:2 ep:5` | season 2, episode 5 | – |
| 48 | `s02 season:3` | season 2 | 4–12 `season: is already set to 2.` |
| 49 | `ep:x` | words `ep`, `x` | 0–4 `ep: needs a number, like ep:5.` |
| 50 | `-s02e05` | exclude `s02e05` | 0–7 `s02e05 cannot be negated.` |
| 51 | `imdb:tt3230854` | imdb `3230854` | – |
| 52 | `imdb:3230854` | imdb `3230854` | – |
| 53 | `imdb:tt12` | words `imdb`, `tt12` | 0–9 `imdb: needs an IMDb id, like imdb:tt3230854.` |
| 54 | `year:2017` | year 2017 | – |
| 55 | `year:17` | words `year`, `17` | 0–7 `year: needs a year, like year:2017.` |
| 56 | `2017` | words `2017` | – |
| 57 | `Mission:Impossible` | phrase-like `mission impossible` | 0–18 `"mission" is not an operator. Searching for it as text.` |
| 58 | `🎬 size:2` | `🎬` dropped (no letter or digit); words `size`, `2` | 3–9 `size: needs a number with a unit, like 2GB.` |
| 59 | `the expanse s02 res:1080p -hevc` | words `the`, `expanse`; season 2; res `1080p`; exclude `hevc` | – |
| 60 | `dune imdb:tt1160419 res:2160p hdr:dv size:<60gb` | words `dune`; imdb `1160419`; res `2160p`; hdr `DV`; size max 64424509439 | – |
| 61 | (empty) | nothing | – |

Row 58: `🎬` is one rune but two UTF-16 code units, so `size:2` starts at offset 3, not 2.

Rows 39/40 and 44–46 depend on the categories and indexers passed to `Parse` (`search.Env`).
