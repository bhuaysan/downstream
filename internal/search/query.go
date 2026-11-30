package search

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Env is what Parse needs to know beyond the query text: the Downstream
// categories (for cat:) and the enabled indexers (for indexer:).
type Env struct {
	Categories []EnvCategory
	Indexers   []EnvIndexer
}

// EnvCategory is a Downstream category.
type EnvCategory struct {
	Name string
	// IndexerCategories are the Newznab ids mapped to this category.
	IndexerCategories []int
	IsDefault         bool
}

// EnvIndexer is an enabled indexer.
type EnvIndexer struct {
	ID   string
	Name string
}

// Term is a word or phrase in normalized title tokens. A term with more
// than one token matches only consecutive tokens in this order.
type Term struct {
	Tokens []string
}

// Range is an inclusive range. Strict bounds (<, >) are already moved by
// one unit (byte or second).
type Range struct {
	Min, Max       int64
	HasMin, HasMax bool
}

// Values is the include and exclude list of a value operator: canonical
// display values (docs/search-syntax.md) "1080p", "WEB-DL", "H.265", "DV",
// "EAC3" for res, source, codec, hdr and audio; opnorm'ed names for
// group; indexer ids for indexer.
type Values struct {
	Include []string
	Exclude []string
}

// CategoryValue is one resolved cat: value: either a Downstream category
// (Name set; IDs are its indexerCategories) or Newznab ids (Name "").
type CategoryValue struct {
	Name string
	IDs  []int
}

// Query is a parsed query.
type Query struct {
	// Raw is the query text as given.
	Raw string
	// Include and Exclude are the free-text terms, in query order. Bad
	// parts that count as free text are in here too.
	Include []Term
	Exclude []Term
	// Size is in bytes, Age in seconds.
	Size Range
	Age  Range
	// Resolution, Source, Codec, HDR and Audio hold canonical values.
	Resolution Values
	Source     Values
	Codec      Values
	HDR        Values
	Audio      Values
	// Group holds opnorm'ed group names.
	Group Values
	// Indexers holds indexer ids.
	Indexers Values
	// Categories are the resolved cat: values.
	Categories        []CategoryValue
	ExcludeCategories []CategoryValue
	// Season and Episode are -1 when not set.
	Season  int
	Episode int
	// IMDbID is digits only, "" when not set.
	IMDbID string
	// Year is 0 when not set.
	Year int
	// Problems are sorted by Start.
	Problems []Problem
}

// Parse reads raw by the grammar of docs/search-syntax.md. It never fails:
// whatever it cannot use becomes a Problem and, mostly, free text.
func Parse(raw string, env Env) Query {
	p := &queryParser{raw: raw, env: env, q: Query{Raw: raw, Season: -1, Episode: -1}}
	for i := p.skipSpace(0); i < len(raw); i = p.skipSpace(i) {
		i = p.token(i)
	}
	p.q.Problems = p.utf16Problems()
	return p.q
}

// opnorm lowercases s and keeps only letters, digits and '+'
// (docs/search-syntax.md, "Operators").
func opnorm(s string) string {
	var b strings.Builder
	for _, r := range s {
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '+' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeTokens is rule 6 of the tokenization: remove the inner
// apostrophes, lowercase rune by rune and split at every character that is
// not a letter or a decimal digit. An invalid UTF-8 byte reads as U+FFFD
// and so is a separator.
func normalizeTokens(s string) []string {
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			tokens = append(tokens, b.String())
			b.Reset()
		}
	}
	for _, r := range dropInnerApostrophes(s) {
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// dropInnerApostrophes removes every U+0027 and U+2019 that has a letter or
// a decimal digit on both sides, so grey's becomes greys. Any other
// apostrophe stays and separates like other punctuation. The title and
// release tokenizers use it too.
func dropInnerApostrophes(s string) string {
	rs := []rune(s)
	out := rs[:0]
	for i, r := range rs {
		if (r == '\'' || r == '’') && i > 0 && i+1 < len(rs) &&
			isWordRune(rs[i-1]) && isWordRune(rs[i+1]) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// isWordRune reports whether r is a letter or a decimal digit, the
// characters a title token is made of.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// queryProblem is a Problem with byte offsets.
type queryProblem struct {
	start, end int
	msg        string
}

// queryToken is the position of one token. start includes a leading '-',
// body is where the text after it begins.
type queryToken struct {
	start, body int
	neg         bool
}

type queryParser struct {
	raw      string
	env      Env
	q        Query
	problems []queryProblem
}

func (p *queryParser) problem(start, end int, msg string) {
	p.problems = append(p.problems, queryProblem{start: start, end: end, msg: msg})
}

// utf16Problems converts the byte offsets of the problems to UTF-16 code
// units. An invalid UTF-8 byte counts as one unit.
func (p *queryParser) utf16Problems() []Problem {
	if len(p.problems) == 0 {
		return nil
	}
	offsets := make([]int, len(p.raw)+1)
	units := 0
	for i := 0; i < len(p.raw); {
		r, size := utf8.DecodeRuneInString(p.raw[i:])
		for j := 0; j < size; j++ {
			offsets[i+j] = units
		}
		if r >= 0x10000 {
			units += 2
		} else {
			units++
		}
		i += size
	}
	offsets[len(p.raw)] = units
	out := make([]Problem, len(p.problems))
	for i, pr := range p.problems {
		out[i] = Problem{Start: offsets[pr.start], End: offsets[pr.end], Message: pr.msg}
	}
	return out
}

// addText adds s as one free-text term (included or excluded).
func (p *queryParser) addText(neg bool, s string) {
	tokens := normalizeTokens(s)
	if len(tokens) == 0 {
		return
	}
	if neg {
		p.q.Exclude = append(p.q.Exclude, Term{Tokens: tokens})
	} else {
		p.q.Include = append(p.q.Include, Term{Tokens: tokens})
	}
}

func (p *queryParser) skipSpace(i int) int {
	for i < len(p.raw) && !p.nonSpaceAt(i) {
		_, size := utf8.DecodeRuneInString(p.raw[i:])
		i += size
	}
	return i
}

// nonSpaceAt reports whether the rune at i is not whitespace.
func (p *queryParser) nonSpaceAt(i int) bool {
	r, _ := utf8.DecodeRuneInString(p.raw[i:])
	return !unicode.IsSpace(r)
}

// wordEnd returns the end of the whitespace-delimited run that starts at i.
func (p *queryParser) wordEnd(i int) int {
	for i < len(p.raw) && p.nonSpaceAt(i) {
		_, size := utf8.DecodeRuneInString(p.raw[i:])
		i += size
	}
	return i
}

// token reads the token that starts at start and returns where it ends.
func (p *queryParser) token(start int) int {
	tk := queryToken{start: start, body: start}
	if p.raw[start] == '-' {
		next := start + 1
		if next >= len(p.raw) || !p.nonSpaceAt(next) {
			return next
		}
		tk.neg, tk.body = true, next
	}
	if p.raw[tk.body] == '"' {
		return p.phrase(tk)
	}
	if name, vstart, ok := p.operatorName(tk.body); ok {
		return p.operatorToken(tk, name, vstart)
	}
	return p.word(tk)
}

// operatorName reads "name:" at i, where name is ASCII letters. It returns
// the lowercased name and the offset of the value.
func (p *queryParser) operatorName(i int) (name string, valueStart int, ok bool) {
	j := i
	for j < len(p.raw) && queryIsASCIILetter(p.raw[j]) {
		j++
	}
	if j == i || j >= len(p.raw) || p.raw[j] != ':' {
		return "", 0, false
	}
	return queryLowerASCII(p.raw[i:j]), j + 1, true
}

// phrase reads a phrase (rule 3).
func (p *queryParser) phrase(tk queryToken) int {
	text, end := p.quoted(tk, tk.body)
	p.addText(tk.neg, text)
	return end
}

// quoted reads the quoted text whose opening quote is at open. It returns
// the text without the quotes and the end of the token. A missing closing
// quote runs to the end of the query and adds the problem.
func (p *queryParser) quoted(tk queryToken, open int) (text string, end int) {
	rest := p.raw[open+1:]
	i := strings.IndexByte(rest, '"')
	if i < 0 {
		p.problem(tk.start, len(p.raw), "Missing closing quote.")
		return rest, len(p.raw)
	}
	return rest[:i], open + 1 + i + 1
}

// word reads a season/episode marker or a plain word.
func (p *queryParser) word(tk queryToken) int {
	end := p.wordEnd(tk.body)
	body := p.raw[tk.body:end]
	if season, episode, ok := queryParseMarker(body); ok {
		p.marker(tk, end, body, season, episode)
	} else {
		p.addText(tk.neg, body)
	}
	return end
}

// marker applies a season/episode marker whole or not at all.
func (p *queryParser) marker(tk queryToken, end int, body string, season, episode int) {
	switch {
	case tk.neg:
		p.problem(tk.start, end, body+" cannot be negated.")
		p.addText(true, body)
	case p.q.Season != -1 && p.q.Season != season:
		p.problem(tk.start, end, fmt.Sprintf("season: is already set to %d.", p.q.Season))
	case episode != -1 && p.q.Episode != -1 && p.q.Episode != episode:
		p.problem(tk.start, end, fmt.Sprintf("ep: is already set to %d.", p.q.Episode))
	default:
		p.q.Season = season
		if episode != -1 {
			p.q.Episode = episode
		}
	}
}

// queryParseMarker reads s<season> or s<season>e<episode> (rule 5).
func queryParseMarker(s string) (season, episode int, ok bool) {
	if len(s) < 2 || (s[0] != 's' && s[0] != 'S') {
		return 0, 0, false
	}
	end := queryDigitsEnd(s, 1)
	season, ok = queryParseSmallInt(s[1:end])
	if !ok {
		return 0, 0, false
	}
	if end == len(s) {
		return season, -1, true
	}
	if s[end] != 'e' && s[end] != 'E' {
		return 0, 0, false
	}
	episode, ok = queryParseSmallInt(s[end+1:])
	if !ok {
		return 0, 0, false
	}
	return season, episode, true
}

// queryParseSmallInt reads 1-4 ASCII digits.
func queryParseSmallInt(s string) (int, bool) {
	if len(s) < 1 || len(s) > 4 || queryDigitsEnd(s, 0) != len(s) {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// queryDigitsEnd returns the end of the ASCII digits that start at i.
func queryDigitsEnd(s string, i int) int {
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

func queryIsASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// queryLowerASCII lowercases ASCII letters only, so that no other rune
// (such as the Kelvin sign) can pass for one.
func queryLowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// queryItem is one value of an operator: the text and its byte span.
type queryItem struct {
	text       string
	start, end int
}

// queryOperator describes how one operator reads its value.
type queryOperator struct {
	// example is shown in the empty-value message.
	example string
	// negMsg is the problem for a negated use; "" when negation is allowed.
	negMsg string
	// list operators split an unquoted value at commas and call item for
	// each; badFmt is the problem for an item that item rejects.
	list   bool
	badFmt string
	item   func(p *queryParser, neg bool, item string) bool
	// keep drops items that carry nothing (nil keeps all non-empty items).
	keep func(item string) bool
	// single operators read the whole value. A non-empty msg is a problem;
	// dropped says that the part is not free text then.
	single func(p *queryParser, value string) (msg string, dropped bool)
}

func (p *queryParser) operatorToken(tk queryToken, name string, vstart int) int {
	op, known := queryOperators[name]
	if !known {
		end := p.wordEnd(tk.body)
		p.problem(tk.start, end, fmt.Sprintf("%q is not an operator. Searching for it as text.", name))
		p.addText(tk.neg, p.raw[tk.body:end])
		return end
	}
	var value string
	var end int
	quoted := vstart < len(p.raw) && p.raw[vstart] == '"'
	if quoted {
		value, end = p.quoted(tk, vstart)
	} else {
		end = p.wordEnd(vstart)
		value = p.raw[vstart:end]
	}
	items, comma := op.items(value, quoted, vstart+queryBoolInt(quoted))
	switch {
	case len(items) == 0:
		p.problem(tk.start, end, name+": needs a value, like "+op.example+".")
	case tk.neg && op.negMsg != "":
		p.problem(tk.start, end, op.negMsg)
		p.addText(true, p.raw[tk.body:end])
	case op.list:
		p.listItems(tk, op, items, comma, end)
	default:
		p.singleValue(tk, op, items[0].text, end)
	}
	return end
}

func queryBoolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// items splits the value. comma reports a real list (an unquoted value of a
// list operator that has a comma); then the items carry their own spans.
func (op queryOperator) items(value string, quoted bool, vstart int) (items []queryItem, comma bool) {
	keep := func(s string) bool {
		return s != "" && (op.keep == nil || op.keep(s))
	}
	if !op.list || quoted {
		if strings.TrimFunc(value, unicode.IsSpace) != "" && keep(value) {
			items = append(items, queryItem{text: value, start: vstart, end: vstart + len(value)})
		}
		return items, false
	}
	pos := 0
	for _, part := range strings.Split(value, ",") {
		if keep(part) {
			items = append(items, queryItem{text: part, start: vstart + pos, end: vstart + pos + len(part)})
		}
		pos += len(part) + 1
	}
	return items, strings.Contains(value, ",")
}

func (p *queryParser) listItems(tk queryToken, op queryOperator, items []queryItem, comma bool, end int) {
	for _, it := range items {
		if op.item(p, tk.neg, it.text) {
			continue
		}
		msg := fmt.Sprintf(op.badFmt, it.text)
		if comma {
			p.problem(it.start, it.end, msg)
			p.addText(tk.neg, it.text)
		} else {
			p.problem(tk.start, end, msg)
			p.addText(tk.neg, p.raw[tk.body:end])
		}
	}
}

func (p *queryParser) singleValue(tk queryToken, op queryOperator, value string, end int) {
	msg, dropped := op.single(p, value)
	if msg == "" {
		return
	}
	p.problem(tk.start, end, msg)
	if !dropped {
		p.addText(tk.neg, p.raw[tk.body:end])
	}
}

// queryOperators is read-only.
var queryOperators = map[string]queryOperator{
	"size": {
		example: "size:>2gb",
		negMsg:  "size: cannot be negated. Use size:< or size:> instead.",
		single:  (*queryParser).applySize,
	},
	"age": {
		example: "age:<7d",
		negMsg:  "age: cannot be negated. Use age:< or age:> instead.",
		single:  (*queryParser).applyAge,
	},
	"cat": {
		example: "cat:tv",
		list:    true,
		badFmt:  `"%s" is not a category. Try cat:movies, cat:tv or a category from Settings.`,
		item:    (*queryParser).addCategory,
	},
	"res": {
		example: "res:1080p",
		list:    true,
		badFmt:  `"%s" is not a resolution. Use 480p, 576p, 720p, 1080p or 2160p.`,
		item:    queryValueItem(queryResolutions, func(q *Query) *Values { return &q.Resolution }),
	},
	"source": {
		example: "source:bluray",
		list:    true,
		badFmt:  `"%s" is not a source. Use remux, bluray, web-dl, webrip, hdtv, dvdrip or dvd.`,
		item:    queryValueItem(querySources, func(q *Query) *Values { return &q.Source }),
	},
	"codec": {
		example: "codec:x265",
		list:    true,
		badFmt:  `"%s" is not a codec. Use x264, x265, av1, xvid, mpeg2 or vc1.`,
		item:    queryValueItem(queryCodecs, func(q *Query) *Values { return &q.Codec }),
	},
	"hdr": {
		example: "hdr:dv",
		list:    true,
		badFmt:  `"%s" is not an HDR format. Use dv, hdr10+, hdr10, hdr or hlg.`,
		item:    queryValueItem(queryHDRs, func(q *Query) *Values { return &q.HDR }),
	},
	"audio": {
		example: "audio:atmos",
		list:    true,
		badFmt:  `"%s" is not an audio format. Use aac, ac3, eac3, dts, dts-hd, truehd, atmos, flac, opus or mp3.`,
		item:    queryValueItem(queryAudios, func(q *Query) *Values { return &q.Audio }),
	},
	"group": {
		example: "group:NTb",
		list:    true,
		item:    (*queryParser).addGroup,
		keep:    func(item string) bool { return opnorm(item) != "" },
	},
	"indexer": {
		example: "indexer:kestrel",
		list:    true,
		badFmt:  `"%s" is not an enabled indexer.`,
		item:    (*queryParser).addIndexer,
	},
	"season": {
		example: "season:2",
		negMsg:  "season: cannot be negated.",
		single:  (*queryParser).applySeason,
	},
	"ep": {
		example: "ep:5",
		negMsg:  "ep: cannot be negated.",
		single:  (*queryParser).applyEpisode,
	},
	"imdb": {
		example: "imdb:tt3230854",
		negMsg:  "imdb: cannot be negated.",
		single:  (*queryParser).applyIMDb,
	},
	"year": {
		example: "year:2017",
		negMsg:  "year: cannot be negated.",
		single:  (*queryParser).applyYear,
	},
}

// The value tables map opnorm(value) to the canonical values
// (docs/search-syntax.md). They are read-only.
var (
	queryResolutions = map[string][]string{
		"480p": {"480p"}, "480": {"480p"},
		"576p": {"576p"}, "576": {"576p"},
		"720p": {"720p"}, "720": {"720p"},
		"1080p": {"1080p"}, "1080": {"1080p"},
		"2160p": {"2160p"}, "2160": {"2160p"},
		"4k": {"2160p"}, "uhd": {"2160p"},
		"sd": {"480p", "576p"},
	}
	querySources = map[string][]string{
		"remux":  {"Remux"},
		"bluray": {"BluRay"}, "bdrip": {"BluRay"}, "brrip": {"BluRay"}, "bd": {"BluRay"},
		"webdl": {"WEB-DL"}, "web": {"WEB-DL"},
		"webrip": {"WEBRip"},
		"hdtv":   {"HDTV"},
		"dvdrip": {"DVDRip"},
		"dvd":    {"DVD"}, "dvdr": {"DVD"},
	}
	queryCodecs = map[string][]string{
		"h264": {"H.264"}, "x264": {"H.264"}, "avc": {"H.264"},
		"h265": {"H.265"}, "x265": {"H.265"}, "hevc": {"H.265"},
		"av1":   {"AV1"},
		"xvid":  {"XviD"},
		"mpeg2": {"MPEG-2"},
		"vc1":   {"VC-1"},
	}
	queryHDRs = map[string][]string{
		"dv": {"DV"}, "dovi": {"DV"}, "dolbyvision": {"DV"},
		"hdr10+": {"HDR10+"}, "hdr10plus": {"HDR10+"},
		"hdr10": {"HDR10"},
		"hdr":   {"HDR"},
		"hlg":   {"HLG"},
	}
	queryAudios = map[string][]string{
		"aac": {"AAC"},
		"ac3": {"AC3"}, "dd": {"AC3"},
		"eac3": {"EAC3"}, "ddp": {"EAC3"}, "dd+": {"EAC3"},
		"dts":   {"DTS"},
		"dtshd": {"DTS-HD MA"}, "dtshdma": {"DTS-HD MA"}, "dtsma": {"DTS-HD MA"},
		"dtsx":   {"DTS:X"},
		"truehd": {"TrueHD"},
		"atmos":  {"Atmos"},
		"flac":   {"FLAC"},
		"opus":   {"Opus"},
		"mp3":    {"MP3"},
	}
	queryCategoryAliases = map[string][]int{
		"movies": {2000}, "movie": {2000},
		"tv":  {5000},
		"uhd": {2045, 5045}, "4k": {2045, 5045},
		"hd":    {2040, 5040},
		"sd":    {2030, 5030},
		"anime": {5070},
		"music": {3000}, "audio": {3000},
		"audiobook": {3030}, "audiobooks": {3030},
		"books": {7000}, "ebook": {7000}, "ebooks": {7000},
		"pc": {4000}, "software": {4000},
		"console": {1000}, "games": {1000},
		"xxx":   {6000},
		"other": {8000},
	}
	querySizeUnits = map[string]int64{
		"b": 1,
		"k": 1 << 10, "kb": 1 << 10,
		"m": 1 << 20, "mb": 1 << 20,
		"g": 1 << 30, "gb": 1 << 30,
		"t": 1 << 40, "tb": 1 << 40,
	}
	queryAgeUnits = map[string]int64{
		"h": 3600,
		"d": 86400,
		"w": 7 * 86400,
		"m": 30 * 86400,
		"y": 365 * 86400,
	}
)

// queryAppendUnique appends the values that the list does not hold yet.
func queryAppendUnique[T comparable](list []T, vals ...T) []T {
	for _, v := range vals {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}

// queryAddValues adds vals to the include or exclude list.
func queryAddValues(v *Values, neg bool, vals ...string) {
	if neg {
		v.Exclude = queryAppendUnique(v.Exclude, vals...)
	} else {
		v.Include = queryAppendUnique(v.Include, vals...)
	}
}

// queryValueItem builds the item function of a table operator.
func queryValueItem(table map[string][]string, field func(*Query) *Values) func(*queryParser, bool, string) bool {
	return func(p *queryParser, neg bool, item string) bool {
		vals, ok := table[opnorm(item)]
		if ok {
			queryAddValues(field(&p.q), neg, vals...)
		}
		return ok
	}
}

func (p *queryParser) addGroup(neg bool, item string) bool {
	queryAddValues(&p.q.Group, neg, opnorm(item))
	return true
}

func (p *queryParser) addIndexer(neg bool, item string) bool {
	key := opnorm(item)
	for _, ix := range p.env.Indexers {
		if ix.ID == item || (key != "" && key == opnorm(ix.Name)) {
			queryAddValues(&p.q.Indexers, neg, ix.ID)
			return true
		}
	}
	return false
}

func (p *queryParser) addCategory(neg bool, item string) bool {
	cv, ok := p.category(item)
	if !ok {
		return false
	}
	list := &p.q.Categories
	if neg {
		list = &p.q.ExcludeCategories
	}
	if !slices.ContainsFunc(*list, func(c CategoryValue) bool {
		return c.Name == cv.Name && slices.Equal(c.IDs, cv.IDs)
	}) {
		*list = append(*list, cv)
	}
	return true
}

// category resolves a cat: value: a Newznab id, a Downstream category or
// an alias, in this order.
func (p *queryParser) category(item string) (CategoryValue, bool) {
	if queryDigitsEnd(item, 0) == len(item) {
		id, err := strconv.Atoi(item)
		if len(item) > 9 || err != nil {
			return CategoryValue{}, false
		}
		return CategoryValue{IDs: []int{id}}, true
	}
	key := opnorm(item)
	if key == "" {
		return CategoryValue{}, false
	}
	for _, c := range p.env.Categories {
		if opnorm(c.Name) == key {
			return CategoryValue{Name: c.Name, IDs: slices.Clone(c.IndexerCategories)}, true
		}
	}
	if ids, ok := queryCategoryAliases[key]; ok {
		return CategoryValue{IDs: slices.Clone(ids)}, true
	}
	return CategoryValue{}, false
}

func (p *queryParser) applySize(value string) (string, bool) {
	r, msg := queryParseBounds(value, queryParseSizeNumber, queryBoundMessages{
		number: "size: needs a number with a unit, like 2GB.",
		bare:   "size: needs <, > or a range, like size:>2gb or size:1gb-4gb.",
		order:  "size: the first number must be the smaller one.",
	})
	if msg == "" {
		p.q.Size = queryNarrow(p.q.Size, r)
	}
	return msg, false
}

func (p *queryParser) applyAge(value string) (string, bool) {
	r, msg := queryParseBounds(value, queryParseAgeNumber, queryBoundMessages{
		number: "age: needs a number with a unit, like 7d.",
		bare:   "age: needs <, > or a range, like age:<7d or age:1d-7d.",
		order:  "age: the first number must be the smaller one.",
	})
	if msg == "" {
		p.q.Age = queryNarrow(p.q.Age, r)
	}
	return msg, false
}

func (p *queryParser) applySeason(value string) (string, bool) {
	n, ok := queryParseSmallInt(value)
	switch {
	case !ok:
		return "season: needs a number, like season:2.", false
	case p.q.Season != -1 && p.q.Season != n:
		return fmt.Sprintf("season: is already set to %d.", p.q.Season), true
	}
	p.q.Season = n
	return "", false
}

func (p *queryParser) applyEpisode(value string) (string, bool) {
	n, ok := queryParseSmallInt(value)
	switch {
	case !ok:
		return "ep: needs a number, like ep:5.", false
	case p.q.Episode != -1 && p.q.Episode != n:
		return fmt.Sprintf("ep: is already set to %d.", p.q.Episode), true
	}
	p.q.Episode = n
	return "", false
}

func (p *queryParser) applyIMDb(value string) (string, bool) {
	digits := value
	if len(digits) >= 2 && queryLowerASCII(digits[:2]) == "tt" {
		digits = digits[2:]
	}
	if (len(digits) != 7 && len(digits) != 8) || queryDigitsEnd(digits, 0) != len(digits) {
		return "imdb: needs an IMDb id, like imdb:tt3230854.", false
	}
	if p.q.IMDbID != "" && p.q.IMDbID != digits {
		return "imdb: is already set to tt" + p.q.IMDbID + ".", true
	}
	p.q.IMDbID = digits
	return "", false
}

func (p *queryParser) applyYear(value string) (string, bool) {
	year, ok := 0, len(value) == 4 && queryDigitsEnd(value, 0) == 4
	if ok {
		year, _ = strconv.Atoi(value)
		ok = year >= 1900 && year <= 2099
	}
	switch {
	case !ok:
		return "year: needs a year, like year:2017.", false
	case p.q.Year != 0 && p.q.Year != year:
		return fmt.Sprintf("year: is already set to %d.", p.q.Year), true
	}
	p.q.Year = year
	return "", false
}

// queryNarrow intersects two ranges.
func queryNarrow(a, b Range) Range {
	if b.HasMin && (!a.HasMin || b.Min > a.Min) {
		a.Min, a.HasMin = b.Min, true
	}
	if b.HasMax && (!a.HasMax || b.Max < a.Max) {
		a.Max, a.HasMax = b.Max, true
	}
	return a
}

type queryBoundMessages struct {
	number, bare, order string
}

// queryParseBounds reads <N, <=N, >N, >=N or N-M (docs/search-syntax.md,
// size:). Lower bounds round down and upper bounds round up; a strict
// bound then moves by one. msg is the problem, "" on success.
func queryParseBounds(value string, num func(string) (*big.Rat, bool), m queryBoundMessages) (r Range, msg string) {
	for _, cmp := range []string{"<=", ">=", "<", ">"} {
		if rest, ok := strings.CutPrefix(value, cmp); ok {
			return queryCompare(cmp, rest, num, m.number)
		}
	}
	if i := strings.IndexByte(value, '-'); i >= 0 {
		lo, ok1 := num(value[:i])
		hi, ok2 := num(value[i+1:])
		switch {
		case !ok1 || !ok2:
			return Range{}, m.number
		case lo.Cmp(hi) > 0:
			return Range{}, m.order
		}
		return Range{Min: queryFloor(lo).Int64(), HasMin: true, Max: queryCeil(hi).Int64(), HasMax: true}, ""
	}
	if _, ok := num(value); ok {
		return Range{}, m.bare
	}
	return Range{}, m.number
}

func queryCompare(cmp, rest string, num func(string) (*big.Rat, bool), numberMsg string) (Range, string) {
	v, ok := num(rest)
	if !ok {
		return Range{}, numberMsg
	}
	one := big.NewInt(1)
	switch cmp {
	case ">=":
		return Range{Min: queryFloor(v).Int64(), HasMin: true}, ""
	case ">":
		lo := queryFloor(v)
		if !lo.IsInt64() || lo.Int64() == 1<<63-1 {
			return Range{}, numberMsg
		}
		return Range{Min: lo.Add(lo, one).Int64(), HasMin: true}, ""
	case "<=":
		return Range{Max: queryCeil(v).Int64(), HasMax: true}, ""
	default:
		hi := queryCeil(v)
		return Range{Max: hi.Sub(hi, one).Int64(), HasMax: true}, ""
	}
}

func queryFloor(r *big.Rat) *big.Int {
	return new(big.Int).Quo(r.Num(), r.Denom())
}

func queryCeil(r *big.Rat) *big.Int {
	q, rem := new(big.Int).QuoRem(r.Num(), r.Denom(), new(big.Int))
	if rem.Sign() != 0 {
		q.Add(q, big.NewInt(1))
	}
	return q
}

// queryFits returns r when its ceiling is within int64.
func queryFits(r *big.Rat) (*big.Rat, bool) {
	if !queryCeil(r).IsInt64() {
		return nil, false
	}
	return r, true
}

// queryParseSizeNumber reads "digits" or "digits.digits" and a unit, and
// returns the exact byte count.
func queryParseSizeNumber(s string) (*big.Rat, bool) {
	end := queryDigitsEnd(s, 0)
	if end == 0 {
		return nil, false
	}
	digits, frac := s[:end], ""
	if end < len(s) && s[end] == '.' {
		fracEnd := queryDigitsEnd(s, end+1)
		if fracEnd == end+1 {
			return nil, false
		}
		frac = s[end+1 : fracEnd]
		end = fracEnd
	}
	mult, ok := querySizeUnits[queryLowerASCII(s[end:])]
	if !ok {
		return nil, false
	}
	num, ok := new(big.Int).SetString(digits+frac, 10)
	if !ok {
		return nil, false
	}
	den := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(len(frac))), nil)
	r := new(big.Rat).SetFrac(num, den)
	return queryFits(r.Mul(r, new(big.Rat).SetInt64(mult)))
}

// queryParseAgeNumber reads a whole number and a unit, and returns the
// exact number of seconds.
func queryParseAgeNumber(s string) (*big.Rat, bool) {
	end := queryDigitsEnd(s, 0)
	if end == 0 || end != len(s)-1 {
		return nil, false
	}
	factor, ok := queryAgeUnits[queryLowerASCII(s[end:])]
	if !ok {
		return nil, false
	}
	n, ok := new(big.Int).SetString(s[:end], 10)
	if !ok {
		return nil, false
	}
	r := new(big.Rat).SetInt(n)
	return queryFits(r.Mul(r, new(big.Rat).SetInt64(factor)))
}
