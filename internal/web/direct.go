package web

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// directFetch GETs the page itself: http/https only, at most 5 redirects,
// a 5 MB body cap and a 20 s timeout. HTML becomes readable text; plain
// text, Markdown, JSON and similar formats come back as they are.
func (c *Client) directFetch(ctx context.Context, u *url.URL, maxChars int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, directTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("fetch %s: %w", u, err)
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/markdown;q=0.9,text/plain;q=0.9,application/json;q=0.8,*/*;q=0.5")
	resp, err := c.directHTTP.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err
		}
		return "", fmt.Errorf("fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return "", statusError(u, resp)
	}

	ct := resp.Header.Get("Content-Type")
	mediaType, params, _ := mime.ParseMediaType(ct)
	if isPDF(mediaType) {
		return "", &pdfError{url: u.String()}
	}
	if mediaType != "" && !isHTML(mediaType) && !isPlain(mediaType) {
		return "", fmt.Errorf("not a text page (content-type %s)", ct)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDirectBytes))
	if err != nil {
		return "", fmt.Errorf("fetch %s: reading the page: %w", u, err)
	}
	if mediaType == "" {
		ct = http.DetectContentType(body)
		mediaType, params, _ = mime.ParseMediaType(ct)
		if isPDF(mediaType) {
			return "", &pdfError{url: u.String()}
		}
		if !isHTML(mediaType) && !isPlain(mediaType) {
			return "", fmt.Errorf("not a text page (content-type %s)", ct)
		}
	}
	body = toUTF8(body, params["charset"])

	var text string
	if isHTML(mediaType) {
		text = htmlToText(body, resp.Request.URL)
	} else {
		text = strings.TrimSpace(string(body))
	}
	if text == "" {
		return "", fmt.Errorf("fetch %s: the page has no readable text", u)
	}
	if isHTML(mediaType) && challengePage(text) {
		return "", fmt.Errorf("fetch %s: the site sent a bot check instead of the page", u)
	}
	return cutText(text, maxChars, false), nil
}

var (
	reChallengeTitle = regexp.MustCompile(`(?i)^#?\s*(just a moment|attention required|please wait|access denied|are you a robot|security check|ddos-guard|checking your browser|verify you are human)`)
	reChallengeText  = regexp.MustCompile(`(?i)(enable javascript and cookies to continue|checking (if the site connection is secure|your browser)|verify(ing)? you are (a )?human|captcha-delivery|press (and|&) hold|unusual traffic from your (computer )?network)`)
)

// challengePage reports an access challenge (Cloudflare, DDoS-Guard, a
// CAPTCHA wall) in place of the page: a short text that says so.
func challengePage(text string) bool {
	if runeLen(text) > 3000 {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return reChallengeTitle.MatchString(first) || reChallengeText.MatchString(text)
}

// StatusError is a page that answered with an error status. Text is what
// it said, as readable text, when it was a text page: an API's error
// often names the cause.
type StatusError struct {
	URL  string
	Code int
	Text string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("fetch %s: HTTP %d %s", e.URL, e.Code, http.StatusText(e.Code))
}

// PageStatus is the status line: "HTTP 500 Internal Server Error".
func (e *StatusError) PageStatus() string {
	return strings.TrimSpace(fmt.Sprintf("HTTP %d %s", e.Code, http.StatusText(e.Code)))
}

// PageBody is what the page said.
func (e *StatusError) PageBody() string { return e.Text }

// statusError reads the text of a page that answered with an error status,
// when it is a text page.
func statusError(u *url.URL, resp *http.Response) error {
	e := &StatusError{URL: u.String(), Code: resp.StatusCode}
	mediaType, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDirectBytes))
	if err != nil || len(body) == 0 {
		return e
	}
	if mediaType == "" {
		mediaType, params, _ = mime.ParseMediaType(http.DetectContentType(body))
	}
	switch {
	case isHTML(mediaType):
		e.Text = htmlToText(toUTF8(body, params["charset"]), resp.Request.URL)
	case isPlain(mediaType):
		e.Text = strings.TrimSpace(string(toUTF8(body, params["charset"])))
	}
	return e
}

func isHTML(mediaType string) bool {
	return mediaType == "text/html" || mediaType == "application/xhtml+xml"
}

func isPDF(mediaType string) bool {
	return mediaType == "application/pdf" || mediaType == "application/x-pdf"
}

// pdfError is a page that is a PDF: Kyro reads none itself. Exa may read a
// public one (Fetch); one on this machine or the local network is not read.
type pdfError struct {
	url   string
	local bool // on this machine or the local network: never sent to Exa
	exa   string
}

func (e *pdfError) Error() string {
	switch {
	case e.local:
		return "PDF not read: " + e.url + " is a PDF on this computer or the local network. Kyro reads no PDFs itself, " +
			"and a local address is never sent to Exa; save it with a command (curl -o file.pdf <url>) and read it with a PDF tool such as pdftotext"
	case e.exa != "":
		return "PDF not read: " + e.url + " is a PDF, which Kyro reads only through Exa, and Exa could not read it (" + e.exa + ")"
	}
	return "PDF not read: " + e.url + " is a PDF, which Kyro reads only through Exa, and Exa is not asked just now (it refused or rate-limited the last request)"
}

// isPlain lists the types returned as they are: text/plain, text/markdown,
// JSON and other text formats an agent reads directly.
func isPlain(mediaType string) bool {
	switch {
	case strings.HasPrefix(mediaType, "text/"):
		return true
	case mediaType == "application/json", strings.HasSuffix(mediaType, "+json"),
		mediaType == "application/xml", strings.HasSuffix(mediaType, "+xml"),
		mediaType == "application/x-ndjson", mediaType == "application/javascript",
		mediaType == "application/yaml", mediaType == "application/x-yaml", mediaType == "application/toml":
		return true
	}
	return false
}

// toUTF8 converts Latin-1 / Windows-1252 bodies; anything else that is not
// valid UTF-8 has its bad bytes replaced.
func toUTF8(b []byte, charset string) []byte {
	if utf8.Valid(b) {
		return b
	}
	switch strings.ToLower(strings.TrimSpace(charset)) {
	case "", "iso-8859-1", "latin1", "latin-1", "iso8859-1", "windows-1252", "cp1252", "us-ascii", "ascii":
		var sb strings.Builder
		sb.Grow(len(b) + len(b)/8)
		for _, c := range b {
			if c >= 0x80 && c <= 0x9f && cp1252[c-0x80] != 0 {
				sb.WriteRune(cp1252[c-0x80])
			} else {
				sb.WriteRune(rune(c))
			}
		}
		return []byte(sb.String())
	}
	return []byte(strings.ToValidUTF8(string(b), "�"))
}

// cp1252 maps Windows-1252 bytes 0x80-0x9F (0 = same as Latin-1).
var cp1252 = [32]rune{
	'€', 0, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0, 'Ž', 0,
	0, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0, 'ž', 'Ÿ',
}
