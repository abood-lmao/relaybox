// Package har builds HTTP Archive 1.2 documents from captured requests.
//
// Exports use the stored request, which was redacted before it was written,
// and apply the current redaction policy again. Redacted values stay
// redacted. Nothing in a HAR file is executed or sent anywhere.
package har

import (
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/abood-lmao/relaybox/internal/capture"
	"github.com/abood-lmao/relaybox/internal/redact"
	"github.com/abood-lmao/relaybox/internal/storage"
)

// Version is the HAR specification version this package writes.
const Version = "1.2"

// Notice is included as the log comment on every export.
const Notice = "Relaybox redacted the configured sensitive headers and fields before export. " +
	"Bodies can still contain personal data or secrets that the redaction rules did not match. " +
	"Review this file before sharing it."

// File is a HAR 1.2 document.
type File struct {
	Log Log `json:"log"`
}

// Log is the HAR log object.
type Log struct {
	Version string  `json:"version"`
	Creator Creator `json:"creator"`
	Entries []Entry `json:"entries"`
	Comment string  `json:"comment,omitempty"`
}

// Creator names the tool that wrote the file.
type Creator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Entry is one request/response pair.
type Entry struct {
	StartedDateTime string   `json:"startedDateTime"`
	Time            float64  `json:"time"`
	Request         Request  `json:"request"`
	Response        Response `json:"response"`
	Cache           Cache    `json:"cache"`
	Timings         Timings  `json:"timings"`
}

// Request is the HAR request object.
type Request struct {
	Method      string   `json:"method"`
	URL         string   `json:"url"`
	HTTPVersion string   `json:"httpVersion"`
	Cookies     []Cookie `json:"cookies"`
	Headers     []NV     `json:"headers"`
	QueryString []NV     `json:"queryString"`
	PostData    *Post    `json:"postData,omitempty"`
	HeadersSize int      `json:"headersSize"`
	BodySize    int64    `json:"bodySize"`
}

// Response is the HAR response object.
type Response struct {
	Status      int      `json:"status"`
	StatusText  string   `json:"statusText"`
	HTTPVersion string   `json:"httpVersion"`
	Cookies     []Cookie `json:"cookies"`
	Headers     []NV     `json:"headers"`
	Content     Content  `json:"content"`
	RedirectURL string   `json:"redirectURL"`
	HeadersSize int      `json:"headersSize"`
	BodySize    int64    `json:"bodySize"`
}

// Content is a response body.
type Content struct {
	Size     int64  `json:"size"`
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Encoding string `json:"encoding,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// Post is a request body. HAR 1.2 has no encoding field here; binary bodies
// are base64 in text and say so in comment.
type Post struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// NV is a name/value pair used for headers and query parameters.
type NV struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Cookie is present so the required cookies array can be empty. Relaybox
// does not parse cookies into this list; the Cookie header is kept as stored.
type Cookie struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Cache is the required empty cache object. Relaybox does not record cache state.
type Cache struct{}

// Timings records how long handling the request took. Relaybox only knows
// the total, which is reported as wait. Unavailable phases are -1.
type Timings struct {
	Send    float64 `json:"send"`
	Wait    float64 `json:"wait"`
	Receive float64 `json:"receive"`
}

// BuildOptions control an export.
type BuildOptions struct {
	IncludeBodies bool
	Version       string
	PublicBaseURL string
}

// Build creates a HAR document. publicBaseURL is the server's public base,
// without a trailing slash, used to reconstruct capture URLs.
func Build(reqs []storage.CapturedRequest, policy redact.Policy, opts BuildOptions) File {
	ver := opts.Version
	if ver == "" {
		ver = "dev"
	}
	f := File{Log: Log{
		Version: Version,
		Creator: Creator{Name: "relaybox", Version: ver},
		Comment: Notice,
		Entries: make([]Entry, 0, len(reqs)),
	}}
	base := strings.TrimRight(opts.PublicBaseURL, "/")
	for _, req := range reqs {
		f.Log.Entries = append(f.Log.Entries, entry(req, policy, opts.IncludeBodies, base))
	}
	return f
}

func entry(req storage.CapturedRequest, policy redact.Policy, includeBodies bool, base string) Entry {
	header := http.Header{}
	for k, v := range req.Headers {
		header[k] = append([]string(nil), v...)
	}
	headers, _ := policy.Headers(header)
	query, rawQuery, _ := policy.Query(req.RawQuery)

	ms := float64(req.Duration.Microseconds()) / 1000
	if ms < 0 {
		ms = 0
	}
	started := req.ReceivedAt.UTC().Format("2006-01-02T15:04:05.000Z")

	h := Request{
		Method:      req.Method,
		URL:         requestURL(base, req, rawQuery),
		HTTPVersion: "HTTP/1.1",
		Cookies:     []Cookie{},
		Headers:     headerList(headers),
		QueryString: queryList(query),
		HeadersSize: -1,
		BodySize:    0,
	}
	if includeBodies {
		body, _ := policy.Body(req.ContentType, req.Body, req.BodyTruncated)
		h.BodySize = int64(len(body))
		if len(body) > 0 {
			text, _, comment := bodyText(body)
			h.PostData = &Post{MimeType: mimeOrOctet(req.ContentType), Text: text, Comment: comment}
		}
	}

	respHeader := http.Header{}
	for k, v := range req.ResponseHeaders {
		respHeader[k] = append([]string(nil), v...)
	}
	respBody := req.ResponseBody
	if !includeBodies {
		respBody = nil
	}
	text, enc, comment := bodyText(respBody)
	contentType := respHeader.Get("Content-Type")
	statusText := http.StatusText(req.ResponseStatus)
	if statusText == "" {
		statusText = ""
	}
	return Entry{
		StartedDateTime: started,
		Time:            ms,
		Request:         h,
		Response: Response{
			Status:      req.ResponseStatus,
			StatusText:  statusText,
			HTTPVersion: "HTTP/1.1",
			Cookies:     []Cookie{},
			Headers:     headerList(map[string][]string(respHeader)),
			Content: Content{
				Size:     int64(len(respBody)),
				MimeType: mimeOrOctet(contentType),
				Text:     text,
				Encoding: enc,
				Comment:  comment,
			},
			RedirectURL: "",
			HeadersSize: -1,
			BodySize:    int64(len(respBody)),
		},
		Cache:   Cache{},
		Timings: Timings{Send: -1, Wait: ms, Receive: -1},
	}
}

func requestURL(base string, req storage.CapturedRequest, rawQuery string) string {
	u := base + capture.PathPrefix + req.EndpointPublicID
	if req.Path != "" && req.Path != "/" {
		if strings.HasPrefix(req.Path, "/") {
			u += req.Path
		} else {
			u += "/" + req.Path
		}
	}
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	return u
}

func headerList(h map[string][]string) []NV {
	out := []NV{}
	names := make([]string, 0, len(h))
	for name := range h {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		for _, v := range h[name] {
			out = append(out, NV{Name: name, Value: v})
		}
	}
	return out
}

func queryList(pairs []redact.Pair) []NV {
	out := make([]NV, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, NV{Name: p[0], Value: p[1]})
	}
	return out
}

func bodyText(b []byte) (text, encoding, comment string) {
	if len(b) == 0 {
		return "", "", ""
	}
	if utf8.Valid(b) && !containsNUL(b) {
		return string(b), "", ""
	}
	return base64.StdEncoding.EncodeToString(b), "base64", "text is base64-encoded because the body is not UTF-8 text"
}

func containsNUL(b []byte) bool {
	for _, c := range b {
		if c == 0 {
			return true
		}
	}
	return false
}

func mimeOrOctet(ct string) string {
	if strings.TrimSpace(ct) == "" {
		return "application/octet-stream"
	}
	return ct
}
