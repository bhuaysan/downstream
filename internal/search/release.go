package search

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// releaseKind is the kind of tag a release token stands for.
type releaseKind int

const (
	releaseKindNone releaseKind = iota
	releaseKindResolution
	releaseKindSource
	releaseKindCodec
	releaseKindHDR
	releaseKindAudio
)

// releaseTag is a recognised tag: its kind and canonical display value
// (docs/search-syntax.md).
type releaseTag struct {
	kind  releaseKind
	value string
}

// releaseMaxGroupLen is the longest group name in characters (rule 2).
const releaseMaxGroupLen = 30

// releaseSingleTags maps a token after releaseOpnorm to its tag (rule 7):
// every spelling search-syntax.md accepts plus the extra spellings of
// docs/search.md. Bare numbers ("1080") and "sd" are deliberately absent.
// Read-only.
var releaseSingleTags = map[string]releaseTag{
	"480p":  {releaseKindResolution, "480p"},
	"576p":  {releaseKindResolution, "576p"},
	"720p":  {releaseKindResolution, "720p"},
	"1080p": {releaseKindResolution, "1080p"},
	"1080i": {releaseKindResolution, "1080p"},
	"2160p": {releaseKindResolution, "2160p"},
	"4k":    {releaseKindResolution, "2160p"},
	"uhd":   {releaseKindResolution, "2160p"},

	"remux":   {releaseKindSource, "Remux"},
	"bdremux": {releaseKindSource, "Remux"},
	"bluray":  {releaseKindSource, "BluRay"},
	"bdrip":   {releaseKindSource, "BluRay"},
	"brrip":   {releaseKindSource, "BluRay"},
	"bd":      {releaseKindSource, "BluRay"},
	"webdl":   {releaseKindSource, "WEB-DL"},
	"web":     {releaseKindSource, "WEB-DL"},
	"webrip":  {releaseKindSource, "WEBRip"},
	"hdtv":    {releaseKindSource, "HDTV"},
	"dvdrip":  {releaseKindSource, "DVDRip"},
	"dvd":     {releaseKindSource, "DVD"},
	"dvdr":    {releaseKindSource, "DVD"},

	"h264":  {releaseKindCodec, "H.264"},
	"x264":  {releaseKindCodec, "H.264"},
	"avc":   {releaseKindCodec, "H.264"},
	"h265":  {releaseKindCodec, "H.265"},
	"x265":  {releaseKindCodec, "H.265"},
	"hevc":  {releaseKindCodec, "H.265"},
	"av1":   {releaseKindCodec, "AV1"},
	"xvid":  {releaseKindCodec, "XviD"},
	"mpeg2": {releaseKindCodec, "MPEG-2"},
	"vc1":   {releaseKindCodec, "VC-1"},

	"dv":          {releaseKindHDR, "DV"},
	"dovi":        {releaseKindHDR, "DV"},
	"dolbyvision": {releaseKindHDR, "DV"},
	"hdr10+":      {releaseKindHDR, "HDR10+"},
	"hdr10plus":   {releaseKindHDR, "HDR10+"},
	"hdr10":       {releaseKindHDR, "HDR10"},
	"hdr":         {releaseKindHDR, "HDR"},
	"hlg":         {releaseKindHDR, "HLG"},

	"aac":     {releaseKindAudio, "AAC"},
	"ac3":     {releaseKindAudio, "AC3"},
	"dd":      {releaseKindAudio, "AC3"},
	"eac3":    {releaseKindAudio, "EAC3"},
	"ddp":     {releaseKindAudio, "EAC3"},
	"dd+":     {releaseKindAudio, "EAC3"},
	"dts":     {releaseKindAudio, "DTS"},
	"dtshd":   {releaseKindAudio, "DTS-HD MA"},
	"dtshdma": {releaseKindAudio, "DTS-HD MA"},
	"dtsma":   {releaseKindAudio, "DTS-HD MA"},
	"dtsx":    {releaseKindAudio, "DTS:X"},
	"truehd":  {releaseKindAudio, "TrueHD"},
	"atmos":   {releaseKindAudio, "Atmos"},
	"flac":    {releaseKindAudio, "FLAC"},
	"opus":    {releaseKindAudio, "Opus"},
	"mp3":     {releaseKindAudio, "MP3"},
}

// releaseMultiTag is a spelling that spans neighbouring tokens (rule 7).
type releaseMultiTag struct {
	parts []string
	tag   releaseTag
}

// releaseMultiTags are the multi-token spellings, longest first so that
// DTS-HD.MA is consumed as one value before DTS-HD. Read-only.
var releaseMultiTags = []releaseMultiTag{
	{[]string{"dts", "hd", "ma"}, releaseTag{releaseKindAudio, "DTS-HD MA"}},
	{[]string{"dts", "hd"}, releaseTag{releaseKindAudio, "DTS-HD MA"}},
	{[]string{"dts", "x"}, releaseTag{releaseKindAudio, "DTS:X"}},
	{[]string{"h", "264"}, releaseTag{releaseKindCodec, "H.264"}},
	{[]string{"h", "265"}, releaseTag{releaseKindCodec, "H.265"}},
	{[]string{"mpeg", "2"}, releaseTag{releaseKindCodec, "MPEG-2"}},
	{[]string{"vc", "1"}, releaseTag{releaseKindCodec, "VC-1"}},
	{[]string{"web", "dl"}, releaseTag{releaseKindSource, "WEB-DL"}},
	{[]string{"blu", "ray"}, releaseTag{releaseKindSource, "BluRay"}},
	{[]string{"dolby", "vision"}, releaseTag{releaseKindHDR, "DV"}},
}

// releaseDashedValues are the multi-token values written with a "-" that
// must not be read as "<name>-<group>" (rule 2). Lowercase. Read-only.
var releaseDashedValues = []string{"web-dl", "dts-hd", "dts-x", "mpeg-2", "vc-1", "blu-ray"}

// ParseRelease reads a scene-style release name (docs/search.md,
// "Release-name parser"). It never fails; parts it does not recognise
// stay empty (Season, Episode -1; Year 0).
func ParseRelease(title string) ReleaseInfo {
	info := ReleaseInfo{Season: -1, Episode: -1}

	name := releaseClean(title)
	name, info.Group = releaseSplitGroup(name)
	tokens := releaseTokenize(name)

	se := -1
	for i, tok := range tokens {
		if s, e, ok := releaseSeasonEpisode(tok); ok {
			se, info.Season, info.Episode = i, s, e
			break
		}
	}
	res := releaseFirstKind(tokens, releaseKindResolution)
	yearIdx, year := releaseYear(tokens, se, res)
	info.Year = year

	m := releaseTitleEnd(tokens, se, yearIdx, res)
	tagStart := m
	if m == len(tokens) {
		tagStart = 1 // rule 7: no marker, tags from index 1
	}
	releaseReadTags(tokens, tagStart, &info)
	info.TitleWords = releaseTitleWords(tokens[:m])
	return info
}

// releaseClean applies rule 1: trim, strip a trailing ".nzb" and a
// trailing bracketed tag, trim again.
func releaseClean(s string) string {
	s = strings.TrimSpace(s)
	const ext = ".nzb"
	if len(s) >= len(ext) && strings.EqualFold(s[len(s)-len(ext):], ext) {
		s = strings.TrimSpace(s[:len(s)-len(ext)])
	}
	if strings.HasSuffix(s, "]") {
		if i := strings.LastIndexByte(s, '['); i >= 0 && !releaseHasTagOrYear(s[i+1:len(s)-1]) {
			s = s[:i]
		}
	}
	return strings.TrimSpace(s)
}

// releaseHasTagOrYear reports whether the content of a trailing bracket
// holds a rule 7 tag or a year, so rule 1 keeps the bracket.
func releaseHasTagOrYear(s string) bool {
	tokens := releaseTokenize(s)
	for i := 0; i < len(tokens); {
		if releaseIsYear(tokens[i]) {
			return true
		}
		tag, n := releaseMatch(tokens, i)
		if tag.kind != releaseKindNone {
			return true
		}
		i += n
	}
	return false
}

// releaseIsYear reports whether tok is four digits from 1900 to 2099.
func releaseIsYear(tok string) bool {
	if len(tok) != 4 || releaseDigits(tok) != 4 {
		return false
	}
	y, _ := strconv.Atoi(tok)
	return y >= 1900 && y <= 2099
}

// releaseSplitGroup applies rule 2: it returns the name without the group
// (and its "-") and the group, or the name unchanged and "".
func releaseSplitGroup(s string) (string, string) {
	i := strings.LastIndexByte(s, '-')
	if i < 0 {
		return s, ""
	}
	cand := s[i+1:]
	if !releaseValidGroup(cand) {
		return s, ""
	}
	if before := releaseTokenize(s[:i]); len(before) > 0 {
		joined := strings.ToLower(before[len(before)-1] + "-" + cand)
		if slices.Contains(releaseDashedValues, joined) {
			return s, ""
		}
	}
	return s[:i], cand
}

// releaseValidGroup reports whether s is 1-30 letters, digits or "_".
func releaseValidGroup(s string) bool {
	n := utf8.RuneCountInString(s)
	if n < 1 || n > releaseMaxGroupLen {
		return false
	}
	for _, r := range s {
		if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// releaseTokenize applies rule 3: split at the separators, drop empty
// tokens, keep the original text.
func releaseTokenize(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '.', '_', ' ', '-', '(', ')', '[', ']', '{', '}':
			return true
		}
		return false
	})
}

// releaseOpnorm is opnorm of search-syntax.md: lowercase, keep only
// letters, digits and "+".
func releaseOpnorm(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '+' || unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// releaseSeasonEpisode applies rule 4 to one token: S<1-3 digits> with
// optional E<1-4 digits> repeats, or <1-2 digits>x<2-3 digits>. The
// episode is -1 for a season pack.
func releaseSeasonEpisode(tok string) (season, episode int, ok bool) {
	t := strings.ToLower(tok)
	if strings.HasPrefix(t, "s") {
		n := releaseDigits(t[1:])
		if n < 1 || n > 3 {
			return 0, 0, false
		}
		season, _ = strconv.Atoi(t[1 : 1+n])
		episode = -1
		rest := t[1+n:]
		for rest != "" {
			if rest[0] != 'e' {
				return 0, 0, false
			}
			d := releaseDigits(rest[1:])
			if d < 1 || d > 4 {
				return 0, 0, false
			}
			if episode == -1 {
				episode, _ = strconv.Atoi(rest[1 : 1+d])
			}
			rest = rest[1+d:]
		}
		return season, episode, true
	}
	n := releaseDigits(t)
	if n < 1 || n > 2 || n >= len(t) || t[n] != 'x' {
		return 0, 0, false
	}
	rest := t[n+1:]
	d := releaseDigits(rest)
	if d < 2 || d > 3 || d != len(rest) {
		return 0, 0, false
	}
	season, _ = strconv.Atoi(t[:n])
	episode, _ = strconv.Atoi(rest)
	return season, episode, true
}

// releaseDigits returns the number of leading ASCII digits in s.
func releaseDigits(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// releaseYear applies rule 5: the last four-digit 1900-2099 token at index
// >= 1 before the season/episode token or the first resolution token,
// whichever comes first. It returns the index and the year, or -1 and 0.
func releaseYear(tokens []string, se, res int) (int, int) {
	end := len(tokens)
	for _, i := range []int{se, res} {
		if i >= 0 && i < end {
			end = i
		}
	}
	idx, year := -1, 0
	for i := 1; i < end; i++ {
		if releaseIsYear(tokens[i]) {
			idx = i
			year, _ = strconv.Atoi(tokens[i])
		}
	}
	return idx, year
}

// releaseTitleEnd applies rule 6: the smallest of the season/episode,
// year and first resolution indexes; else the first source at index >= 1;
// else len(tokens).
func releaseTitleEnd(tokens []string, se, year, res int) int {
	m := len(tokens)
	for _, i := range []int{se, year, res} {
		if i >= 0 && i < m {
			m = i
		}
	}
	if m == len(tokens) {
		if src := releaseFirstKind(tokens, releaseKindSource); src >= 0 {
			m = src
		}
	}
	return m
}

// releaseFirstKind returns the index of the first tag of kind at index >=
// 1, or -1.
func releaseFirstKind(tokens []string, kind releaseKind) int {
	for i := 1; i < len(tokens); {
		tag, n := releaseMatch(tokens, i)
		if tag.kind == kind {
			return i
		}
		i += n
	}
	return -1
}

// releaseMatch reads the tag at tokens[i] (rule 7). It returns the tag
// (kind none when there is none) and the number of tokens it consumes,
// at least 1.
func releaseMatch(tokens []string, i int) (releaseTag, int) {
	for _, mt := range releaseMultiTags {
		if releaseMatchParts(tokens[i:], mt.parts) {
			return mt.tag, len(mt.parts)
		}
	}
	key := releaseOpnorm(tokens[i])
	if tag, ok := releaseSingleTags[key]; ok {
		return tag, 1
	}
	// Rule 7: an audio name may carry one glued channel digit (DDP5,
	// TrueHD7). MP3, AC3 and EAC3 matched as names above.
	if n := len(key); n > 1 && key[n-1] >= '0' && key[n-1] <= '9' {
		if tag, ok := releaseSingleTags[key[:n-1]]; ok && tag.kind == releaseKindAudio {
			return tag, 1
		}
	}
	return releaseTag{}, 1
}

// releaseMatchParts reports whether tokens start with parts (after
// releaseOpnorm).
func releaseMatchParts(tokens, parts []string) bool {
	if len(tokens) < len(parts) {
		return false
	}
	for j, p := range parts {
		if releaseOpnorm(tokens[j]) != p {
			return false
		}
	}
	return true
}

// releaseReadTags applies rule 7 to tokens[start:]: first resolution,
// source and codec win (Remux beats any other source); HDR and audio
// collect every value once, in name order.
func releaseReadTags(tokens []string, start int, info *ReleaseInfo) {
	for i := start; i < len(tokens); {
		tag, n := releaseMatch(tokens, i)
		i += n
		switch tag.kind {
		case releaseKindResolution:
			if info.Resolution == "" {
				info.Resolution = tag.value
			}
		case releaseKindSource:
			if info.Source == "" || tag.value == "Remux" {
				info.Source = tag.value
			}
		case releaseKindCodec:
			if info.Codec == "" {
				info.Codec = tag.value
			}
		case releaseKindHDR:
			if !slices.Contains(info.HDR, tag.value) {
				info.HDR = append(info.HDR, tag.value)
			}
		case releaseKindAudio:
			if !slices.Contains(info.Audio, tag.value) {
				info.Audio = append(info.Audio, tag.value)
			}
		case releaseKindNone:
		}
	}
}

// releaseTitleWords applies rule 8: each token has its inner apostrophes
// removed, is lowercased and is split at every non-letter/digit; nil when
// nothing is left.
func releaseTitleWords(tokens []string) []string {
	var words []string
	for _, tok := range tokens {
		words = append(words, strings.FieldsFunc(strings.ToLower(dropInnerApostrophes(tok)), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r)
		})...)
	}
	return words
}
