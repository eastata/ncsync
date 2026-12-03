package dav

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	maxListingBytes      = 32 << 20
	maxListingEntries    = 16_384
	maxListingFieldBytes = 4 << 10
	maxListingPathBytes  = 4 << 10
	maxListingPathTotal  = 8 << 20
	maxListingXMLDepth   = 32
	davNamespace         = "DAV:"
	owncloudNamespace    = "http://owncloud.org/ns"
	nextcloudNamespace   = "http://nextcloud.org/ns"
)

// ListTo streams validated observations to visit. The callback may write them
// to an open provisional scan. Such observations are not evidence of absence
// unless ListTo returns nil; errors can arrive after earlier entries were sent.
func (c *Client) ListTo(ctx context.Context, rel string, depth int, visit func(Entry) error) error {
	if visit == nil {
		return errors.New("DAV listing requires an observation callback")
	}
	if depth != 0 && depth != 1 {
		return fmt.Errorf("DAV listing depth must be 0 or 1, got %d", depth)
	}
	if err := validateDAVPath(rel, true); err != nil {
		return fmt.Errorf("invalid DAV listing path: %w", err)
	}
	resp, err := c.do(ctx, "PROPFIND", rel, map[string]string{
		"Depth":        strconv.Itoa(depth),
		"Content-Type": "application/xml; charset=utf-8",
	}, propfindBody)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusMultiStatus {
		_, readErr := io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		closeErr := resp.Body.Close()
		return errors.Join(&StatusError{Method: "PROPFIND", Path: rel, Code: resp.StatusCode, Status: resp.Status}, readErr, closeErr)
	}
	reader := &listingReader{r: resp.Body}
	parser := listingParser{
		client: c, requested: rel, depth: depth, visit: visit,
		seenPaths: make(map[string]string), foldedPaths: make(map[string]string),
	}
	parseErr := parser.parse(reader)
	if reader.n > maxListingBytes {
		parseErr = errors.Join(parseErr, fmt.Errorf("PROPFIND %q: listing exceeds %d bytes", rel, maxListingBytes))
	}
	closeErr := resp.Body.Close()
	return errors.Join(parseErr, closeErr)
}

// List is a bounded slice adapter for fixtures and callers that need a
// materialized listing. The production reconciler uses ListTo directly.
// New reconciliation code should use ListTo and persist provisional entries.
func (c *Client) List(ctx context.Context, rel string, depth int) ([]Entry, error) {
	entries := make([]Entry, 0, 1)
	err := c.ListTo(ctx, rel, depth, func(entry Entry) error {
		entries = append(entries, entry)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return entries, nil
}

type listingReader struct {
	r io.Reader
	n int64
}

func (r *listingReader) Read(p []byte) (int, error) {
	remaining := int64(maxListingBytes+1) - r.n
	if remaining <= 0 {
		return 0, fmt.Errorf("DAV listing exceeds %d bytes", maxListingBytes)
	}
	if int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := r.r.Read(p)
	r.n += int64(n)
	return n, err
}

type listPropstat struct {
	status     string
	properties map[xml.Name]string
}

type listResponse struct {
	href          string
	hrefCount     int
	status        string
	statusCount   int
	propstatCount int
	properties    map[xml.Name]string
	directory     bool
}

type listCapture struct {
	name  xml.Name
	depth int
	value strings.Builder
	prop  bool
}

type listingParser struct {
	client       *Client
	requested    string
	depth        int
	visit        func(Entry) error
	stack        []xml.Name
	rootSeen     bool
	rootClosed   bool
	response     *listResponse
	propstat     *listPropstat
	property     bool
	capture      *listCapture
	seenPaths    map[string]string
	foldedPaths  map[string]string
	pathBytes    int64
	entries      int
	selfObserved bool
}

func (p *listingParser) parse(r io.Reader) error {
	dec := xml.NewDecoder(r)
	dec.Strict = true
	for {
		token, err := dec.Token()
		if err == io.EOF {
			if !p.rootSeen || !p.rootClosed || p.response != nil || len(p.stack) != 0 {
				return errors.New("PROPFIND: incomplete DAV multistatus XML")
			}
			if !p.selfObserved {
				return fmt.Errorf("PROPFIND %q: listing omitted the requested resource", p.requested)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("PROPFIND %q: malformed or truncated listing XML: %w", p.requested, err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			if err := p.start(t); err != nil {
				return err
			}
		case xml.EndElement:
			if err := p.end(t); err != nil {
				return err
			}
		case xml.CharData:
			if p.capture != nil {
				if p.capture.value.Len()+len(t) > maxListingFieldBytes {
					return fmt.Errorf("PROPFIND %q: XML field exceeds %d bytes", p.requested, maxListingFieldBytes)
				}
				_, _ = p.capture.value.Write(t)
			}
		case xml.Directive:
			return fmt.Errorf("PROPFIND %q: XML directives are not accepted", p.requested)
		case xml.ProcInst:
			if p.rootSeen || !strings.EqualFold(t.Target, "xml") {
				return fmt.Errorf("PROPFIND %q: unexpected XML processing instruction", p.requested)
			}
		}
	}
}

func (p *listingParser) start(start xml.StartElement) error {
	if len(p.stack) >= maxListingXMLDepth {
		return fmt.Errorf("PROPFIND %q: XML nesting exceeds %d", p.requested, maxListingXMLDepth)
	}
	parent := xml.Name{}
	if len(p.stack) > 0 {
		parent = p.stack[len(p.stack)-1]
	}
	if !p.rootSeen {
		if len(p.stack) != 0 || start.Name != (xml.Name{Space: davNamespace, Local: "multistatus"}) {
			return fmt.Errorf("PROPFIND %q: response root is not DAV:multistatus", p.requested)
		}
		p.rootSeen = true
	} else if p.rootClosed {
		return fmt.Errorf("PROPFIND %q: content follows DAV multistatus", p.requested)
	}
	depth := len(p.stack) + 1
	p.stack = append(p.stack, start.Name)

	switch {
	case start.Name == (xml.Name{Space: davNamespace, Local: "response"}) && parent == (xml.Name{Space: davNamespace, Local: "multistatus"}):
		if p.response != nil {
			return fmt.Errorf("PROPFIND %q: nested DAV response", p.requested)
		}
		p.response = &listResponse{properties: make(map[xml.Name]string)}
	case start.Name == (xml.Name{Space: davNamespace, Local: "propstat"}) && p.response != nil && parent == (xml.Name{Space: davNamespace, Local: "response"}):
		if p.propstat != nil {
			return fmt.Errorf("PROPFIND %q: nested DAV propstat", p.requested)
		}
		p.propstat = &listPropstat{properties: make(map[xml.Name]string)}
		p.response.propstatCount++
	case p.response != nil && parent == (xml.Name{Space: davNamespace, Local: "response"}) && start.Name == (xml.Name{Space: davNamespace, Local: "href"}):
		p.response.hrefCount++
		p.capture = &listCapture{name: start.Name, depth: depth}
	case p.response != nil && parent == (xml.Name{Space: davNamespace, Local: "response"}) && start.Name == (xml.Name{Space: davNamespace, Local: "status"}):
		p.response.statusCount++
		p.capture = &listCapture{name: start.Name, depth: depth}
	case p.propstat != nil && parent == (xml.Name{Space: davNamespace, Local: "propstat"}) && start.Name == (xml.Name{Space: davNamespace, Local: "status"}):
		p.capture = &listCapture{name: start.Name, depth: depth}
	case p.propstat != nil && parent == (xml.Name{Space: davNamespace, Local: "propstat"}) && start.Name == (xml.Name{Space: davNamespace, Local: "prop"}):
		// Property elements are captured below.
	case p.propstat != nil && parent == (xml.Name{Space: davNamespace, Local: "prop"}):
		if _, duplicate := p.propstat.properties[start.Name]; duplicate {
			return fmt.Errorf("PROPFIND %q: duplicate property %s in propstat", p.requested, start.Name.Local)
		}
		p.property = true
		p.capture = &listCapture{name: start.Name, depth: depth, prop: true}
	case p.property && start.Name == (xml.Name{Space: davNamespace, Local: "collection"}):
		if p.response != nil {
			p.response.directory = true
		}
	}
	return nil
}

func (p *listingParser) end(end xml.EndElement) error {
	if len(p.stack) == 0 || p.stack[len(p.stack)-1] != end.Name {
		return fmt.Errorf("PROPFIND %q: unbalanced XML element", p.requested)
	}
	depth := len(p.stack)
	if p.capture != nil && p.capture.depth == depth && p.capture.name == end.Name {
		value := p.capture.value.String()
		if p.capture.prop {
			p.propstat.properties[end.Name] = value
			p.property = false
		} else if end.Name == (xml.Name{Space: davNamespace, Local: "href"}) {
			p.response.href = strings.TrimSpace(value)
		} else if p.propstat != nil && end.Name == (xml.Name{Space: davNamespace, Local: "status"}) {
			p.propstat.status = strings.TrimSpace(value)
		} else if p.response != nil && end.Name == (xml.Name{Space: davNamespace, Local: "status"}) {
			p.response.status = strings.TrimSpace(value)
		}
		p.capture = nil
	}

	switch end.Name {
	case xml.Name{Space: davNamespace, Local: "propstat"}:
		if err := p.finishPropstat(); err != nil {
			return err
		}
	case xml.Name{Space: davNamespace, Local: "response"}:
		if err := p.finishResponse(); err != nil {
			return err
		}
	case xml.Name{Space: davNamespace, Local: "multistatus"}:
		if depth != 1 || p.response != nil {
			return fmt.Errorf("PROPFIND %q: invalid DAV multistatus structure", p.requested)
		}
		p.rootClosed = true
	}
	p.stack = p.stack[:depth-1]
	return nil
}

func (p *listingParser) finishPropstat() error {
	if p.propstat == nil || p.response == nil {
		return fmt.Errorf("PROPFIND %q: invalid DAV propstat", p.requested)
	}
	code, err := parseDAVStatus(p.propstat.status)
	if err != nil {
		return fmt.Errorf("PROPFIND %q: invalid propstat status: %w", p.requested, err)
	}
	resourceType := xml.Name{Space: davNamespace, Local: "resourcetype"}
	if code < 200 || code >= 300 {
		if _, requiredFailed := p.propstat.properties[resourceType]; requiredFailed {
			return fmt.Errorf("PROPFIND %q: required resourcetype property failed with status %d", p.requested, code)
		}
		p.propstat = nil
		return nil
	}
	for name, value := range p.propstat.properties {
		if _, duplicate := p.response.properties[name]; duplicate {
			return fmt.Errorf("PROPFIND %q: property %s appears in multiple propstats", p.requested, name.Local)
		}
		p.response.properties[name] = value
	}
	p.propstat = nil
	return nil
}

func (p *listingParser) finishResponse() error {
	r := p.response
	if r == nil || p.propstat != nil || r.hrefCount != 1 || r.propstatCount == 0 {
		return fmt.Errorf("PROPFIND %q: incomplete DAV response or missing required properties", p.requested)
	}
	if r.statusCount > 1 {
		return fmt.Errorf("PROPFIND %q: duplicate response status", p.requested)
	}
	if r.statusCount == 1 {
		code, err := parseDAVStatus(r.status)
		if err != nil || code < 200 || code >= 300 {
			return fmt.Errorf("PROPFIND %q: response status is unsuccessful or malformed", p.requested)
		}
	}
	resourceType := xml.Name{Space: davNamespace, Local: "resourcetype"}
	if _, ok := r.properties[resourceType]; !ok {
		return fmt.Errorf("PROPFIND %q: required resourcetype property is missing", p.requested)
	}
	path, err := p.client.pathFromHref(r.href)
	if err != nil {
		return fmt.Errorf("PROPFIND %q: invalid href: %w", p.requested, err)
	}
	if p.depth == 0 && path != p.requested {
		return fmt.Errorf("PROPFIND %q: Depth:0 response is outside the requested resource", p.requested)
	}
	if p.depth == 1 && path != p.requested && parentOfDAV(path) != p.requested {
		return fmt.Errorf("PROPFIND %q: Depth:1 response is not the resource or a direct child", p.requested)
	}
	if prior, duplicate := p.seenPaths[path]; duplicate {
		if prior != r.href {
			return fmt.Errorf("PROPFIND %q: href alias resolves to duplicate path %q", p.requested, path)
		}
		return fmt.Errorf("PROPFIND %q: duplicate href path %q", p.requested, path)
	}
	folded := cases.Fold().String(norm.NFC.String(path))
	if prior, collision := p.foldedPaths[folded]; collision && prior != path {
		return fmt.Errorf("PROPFIND %q: case or Unicode-normalization collision between %q and %q", p.requested, prior, path)
	}
	p.pathBytes += int64(len(path))
	if len(path) > maxListingPathBytes || p.pathBytes > maxListingPathTotal {
		return fmt.Errorf("PROPFIND %q: listing path budget exceeded", p.requested)
	}
	p.entries++
	if p.entries > maxListingEntries {
		return fmt.Errorf("PROPFIND %q: listing exceeds %d entries", p.requested, maxListingEntries)
	}
	p.seenPaths[path] = r.href
	p.foldedPaths[folded] = path
	if path == p.requested {
		p.selfObserved = true
	}
	entry, err := entryFromDAV(path, r)
	if err != nil {
		return fmt.Errorf("PROPFIND %q: invalid metadata for %q: %w", p.requested, path, err)
	}
	if err := p.visit(entry); err != nil {
		return fmt.Errorf("PROPFIND %q: store provisional observation: %w", p.requested, err)
	}
	p.response = nil
	return nil
}

func parseDAVStatus(value string) (int, error) {
	fields := strings.Fields(value)
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return 0, errors.New("status line is missing HTTP version or code")
	}
	version := strings.Split(strings.TrimPrefix(fields[0], "HTTP/"), ".")
	if len(version) != 2 {
		return 0, errors.New("status line has an invalid HTTP version")
	}
	for _, part := range version {
		if part == "" {
			return 0, errors.New("status line has an invalid HTTP version")
		}
		for _, digit := range part {
			if digit < '0' || digit > '9' {
				return 0, errors.New("status line has an invalid HTTP version")
			}
		}
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil || code < 100 || code > 599 {
		return 0, errors.New("status code is invalid")
	}
	return code, nil
}

func entryFromDAV(path string, response *listResponse) (Entry, error) {
	entry := Entry{Path: path, IsDir: response.directory, Size: -1}
	for name, value := range response.properties {
		switch name {
		case xml.Name{Space: davNamespace, Local: "getetag"}:
			if tag := strings.TrimSpace(value); tag != "" {
				entry.HTTPETag = tag
				entry.ETag = strings.Trim(strings.TrimPrefix(tag, "W/"), `"`)
			}
		case xml.Name{Space: davNamespace, Local: "getcontentlength"}:
			if text := strings.TrimSpace(value); text != "" {
				size, err := strconv.ParseInt(text, 10, 64)
				if err == nil && size >= 0 {
					entry.Size = size
				}
			}
		case xml.Name{Space: davNamespace, Local: "getlastmodified"}:
			if modified, err := http.ParseTime(strings.TrimSpace(value)); err == nil {
				entry.MTime = modified.Unix()
			}
		case xml.Name{Space: owncloudNamespace, Local: "checksums"}:
			entry.Checksum = strings.TrimSpace(value)
		case xml.Name{Space: owncloudNamespace, Local: "fileid"}:
			entry.FileID = strings.TrimSpace(value)
		case xml.Name{Space: owncloudNamespace, Local: "permissions"}:
			entry.Perms = strings.TrimSpace(value)
		case xml.Name{Space: nextcloudNamespace, Local: "is-encrypted"}:
			entry.Encrypted = strings.TrimSpace(value) == "1"
		}
	}
	if !utf8.ValidString(entry.Path) {
		return Entry{}, errors.New("path is not valid UTF-8")
	}
	return entry, nil
}

func (c *Client) pathFromHref(href string) (string, error) {
	u, err := url.Parse(href)
	if err != nil {
		return "", err
	}
	root, err := url.Parse(c.root)
	if err != nil {
		return "", errors.New("configured DAV root is invalid")
	}
	if u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		return "", errors.New("href contains query, fragment, opaque data, or userinfo")
	}
	if u.IsAbs() && (!strings.EqualFold(u.Scheme, root.Scheme) || !strings.EqualFold(u.Host, root.Host)) {
		return "", errors.New("href has a foreign origin")
	}
	if u.Host != "" && !u.IsAbs() {
		return "", errors.New("href has an invalid network-path origin")
	}
	if err := rejectEncodedSeparators(u.EscapedPath()); err != nil {
		return "", err
	}
	path := u.Path
	if !strings.HasPrefix(path, "/") {
		return "", errors.New("href path is not absolute")
	}
	base := strings.TrimSuffix(c.rootPath, "/")
	if path != base && !strings.HasPrefix(path, base+"/") {
		return "", errors.New("href is outside the configured DAV root")
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(path, base), "/")
	rel = strings.TrimSuffix(rel, "/")
	if err := validateDAVPath(rel, true); err != nil {
		return "", err
	}
	return rel, nil
}

func rejectEncodedSeparators(path string) error {
	for i := 0; i+2 < len(path); i++ {
		if path[i] != '%' {
			continue
		}
		n, err := strconv.ParseUint(path[i+1:i+3], 16, 8)
		if err != nil {
			return errors.New("href has invalid percent encoding")
		}
		if n == '/' || n == '\\' {
			return errors.New("href encodes a path separator")
		}
		i += 2
	}
	return nil
}

func validateDAVPath(path string, allowRoot bool) error {
	if path == "" {
		if allowRoot {
			return nil
		}
		return errors.New("empty path")
	}
	if len(path) > maxListingPathBytes || !utf8.ValidString(path) || strings.ContainsAny(path, "\\\x00") {
		return errors.New("path is invalid or too long")
	}
	for _, segment := range strings.Split(path, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return errors.New("path contains an empty or traversal segment")
		}
		for _, r := range segment {
			if r < 0x20 || r == 0x7f {
				return errors.New("path contains a control character")
			}
		}
	}
	return nil
}

func parentOfDAV(path string) string {
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[:i]
	}
	return ""
}
