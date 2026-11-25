package search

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
//
// Stub: returns an empty Query until implemented (errNotImplemented).
func Parse(raw string, env Env) Query {
	_ = env
	return Query{Raw: raw, Season: -1, Episode: -1}
}
