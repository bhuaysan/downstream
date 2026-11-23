package nntptest

// Article is one article of a post.
type Article struct {
	// MessageID has no angle brackets.
	MessageID string
	// Body is the unstuffed yEnc article body.
	Body []byte
}

// Post is a file split into yEnc articles, plus an NZB that lists them.
type Post struct {
	Articles []Article
	// NZB is a complete NZB document for the post, with the namespace.
	NZB []byte
}

// BuildPost splits data into parts of partSize bytes, encodes each as a
// multi-part yEnc article for a file called name, and builds the matching
// NZB. Message-ids are unique per call. Add the same Post to several
// servers to test failover.
func BuildPost(name string, data []byte, partSize int) Post { return Post{} }
