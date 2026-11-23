package nntptest

import (
	"bytes"
	"crypto/rand"
	"encoding/xml"
	"fmt"
	"strconv"

	"downstream/internal/yenc"
)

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

const (
	nzbNamespace = "http://www.newzbin.com/DTD/2003/nzb"
	yencLineLen  = 128
)

type nzbDoc struct {
	XMLName xml.Name `xml:"nzb"`
	Xmlns   string   `xml:"xmlns,attr"`
	File    nzbFile  `xml:"file"`
}

type nzbFile struct {
	Poster   string       `xml:"poster,attr"`
	Date     int64        `xml:"date,attr"`
	Subject  string       `xml:"subject,attr"`
	Groups   []string     `xml:"groups>group"`
	Segments []nzbSegment `xml:"segments>segment"`
}

type nzbSegment struct {
	Bytes  int    `xml:"bytes,attr"`
	Number int    `xml:"number,attr"`
	ID     string `xml:",chardata"`
}

// BuildPost splits data into parts of partSize bytes, encodes each as a
// multi-part yEnc article for a file called name, and builds the matching
// NZB. Message-ids are unique per call. Add the same Post to several
// servers to test failover.
func BuildPost(name string, data []byte, partSize int) Post {
	partSize = max(partSize, 1)
	total := (len(data) + partSize - 1) / partSize
	prefix := rand.Text()

	file := nzbFile{
		Poster:  "nntptest@nntptest.invalid",
		Date:    1700000000,
		Subject: fmt.Sprintf("%q yEnc (1/%d)", name, total),
		Groups:  []string{"alt.binaries.test"},
	}
	post := Post{Articles: make([]Article, 0, total)}
	for i := range total {
		begin := i * partSize
		end := min(begin+partSize, len(data))
		var buf bytes.Buffer
		if err := yenc.Encode(&buf, name, int64(len(data)), i+1, total, int64(begin), data[begin:end], yencLineLen); err != nil {
			// Encode only fails on a failing writer; a bytes.Buffer never does.
			panic("nntptest: yenc encode: " + err.Error())
		}
		id := prefix + "." + strconv.Itoa(i+1) + "@nntptest.invalid"
		post.Articles = append(post.Articles, Article{MessageID: id, Body: buf.Bytes()})
		file.Segments = append(file.Segments, nzbSegment{Bytes: buf.Len(), Number: i + 1, ID: id})
	}

	out, err := xml.MarshalIndent(nzbDoc{Xmlns: nzbNamespace, File: file}, "", "  ")
	if err != nil {
		panic("nntptest: marshal nzb: " + err.Error())
	}
	post.NZB = append([]byte(xml.Header), out...)
	return post
}
