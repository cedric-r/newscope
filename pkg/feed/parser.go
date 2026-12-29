package feed

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/mmcdole/gofeed"

	"github.com/cedric-r/newscope/pkg/domain"
	"github.com/cedric-r/newscope/pkg/safehttp"
)

const defaultMaxFeedBodyBytes = 5 << 20

// Parser parses RSS/Atom feeds
type Parser struct {
	client       *http.Client
	userAgent    string
	timeout      time.Duration
	allowPrivate bool
	maxBodyBytes int64
}

// NewParser creates a new feed parser with SSRF-safe HTTP client and body limit.
func NewParser(timeout time.Duration, userAgent string) *Parser {
	return &Parser{
		client:       safehttp.NewClient(timeout, false),
		userAgent:    userAgent,
		timeout:      timeout,
		maxBodyBytes: defaultMaxFeedBodyBytes,
	}
}

// SetAllowPrivateNetworks allows private/loopback targets (for tests only).
func (p *Parser) SetAllowPrivateNetworks(allow bool) {
	p.allowPrivate = allow
	p.client = safehttp.NewClient(p.timeout, allow)
}

// SetMaxBodyBytes overrides the maximum feed response size.
func (p *Parser) SetMaxBodyBytes(n int64) {
	if n > 0 {
		p.maxBodyBytes = n
	}
}

// Parse fetches and parses a feed from the given URL
func (p *Parser) Parse(ctx context.Context, url string) (*domain.ParsedFeed, error) {
	// fetch feed content
	body, err := p.fetch(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("fetch feed: %w", err)
	}
	defer body.Close()

	// parse feed
	parser := gofeed.NewParser()
	feed, err := parser.Parse(body)
	if err != nil {
		return nil, fmt.Errorf("parse feed: %w", err)
	}

	// convert to our types
	result := &domain.ParsedFeed{
		Title:       feed.Title,
		Description: feed.Description,
		Link:        feed.Link,
		Items:       make([]domain.ParsedItem, 0, len(feed.Items)),
	}

	for _, item := range feed.Items {
		parsedItem := domain.ParsedItem{
			Title:       item.Title,
			Link:        item.Link,
			Description: item.Description,
			Content:     item.Content,
		}

		// set GUID
		if item.GUID != "" {
			parsedItem.GUID = item.GUID
		} else if item.Link != "" {
			parsedItem.GUID = item.Link
		} else {
			parsedItem.GUID = fmt.Sprintf("%s-%s", feed.Title, item.Title)
		}

		// set author
		if item.Author != nil {
			parsedItem.Author = item.Author.Name
		}

		// set published time
		if item.PublishedParsed != nil {
			parsedItem.Published = *item.PublishedParsed
		} else if item.UpdatedParsed != nil {
			parsedItem.Published = *item.UpdatedParsed
		}

		result.Items = append(result.Items, parsedItem)
	}

	return result, nil
}

// fetch retrieves content from a URL
func (p *Parser) fetch(ctx context.Context, urlStr string) (io.ReadCloser, error) {
	if err := (safehttp.Policy{AllowPrivate: p.allowPrivate}).ValidateURL(urlStr); err != nil {
		return nil, fmt.Errorf("validate URL: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("User-Agent", p.userAgent)

	// add browser-like headers
	addBrowserHeaders(req)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch URL: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, p.maxBodyBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read feed body: %w", err)
	}
	if int64(len(data)) > p.maxBodyBytes {
		return nil, fmt.Errorf("feed body exceeds %d bytes", p.maxBodyBytes)
	}

	return io.NopCloser(bytes.NewReader(data)), nil
}
