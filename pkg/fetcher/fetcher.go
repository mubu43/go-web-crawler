// Package fetcher handles HTTP requests and HTML parsing.
//
// # Design Philosophy
//
// This package encapsulates all network I/O and HTML parsing logic.
// In Go, it's idiomatic to:
//   - Return errors instead of throwing exceptions
//   - Use interfaces for testability (http.Client can be mocked)
//   - Handle context cancellation at every blocking operation
//
// # Rate Limiting
//
// We implement per-domain rate limiting using golang.org/x/time/rate.
// This prevents hammering a single server while allowing parallel
// requests to different domains.
package fetcher

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/time/rate"

	"github.com/web-crawler/pkg/types"
)

// Fetcher handles HTTP requests with rate limiting and timeout support.
type Fetcher struct {
	client    *http.Client
	userAgent string
	
	// Per-domain rate limiters
	// This is a sync.Map because multiple goroutines access it concurrently
	rateLimiters sync.Map // map[string]*rate.Limiter
	
	// Rate limit configuration
	requestsPerSecond float64
}

// New creates a new Fetcher with the given configuration.
func New(config *types.CrawlerConfig) *Fetcher {
	return &Fetcher{
		client: &http.Client{
			Timeout: config.RequestTimeout,
			// Don't follow redirects automatically - we want to track them
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return fmt.Errorf("too many redirects")
				}
				return nil
			},
		},
		userAgent:         config.UserAgent,
		requestsPerSecond: 1.0 / config.RateLimit.Seconds(),
	}
}

// getRateLimiter returns the rate limiter for a given domain.
// Creates one if it doesn't exist (lazy initialization).
func (f *Fetcher) getRateLimiter(domain string) *rate.Limiter {
	// Try to load existing limiter
	if limiter, ok := f.rateLimiters.Load(domain); ok {
		return limiter.(*rate.Limiter)
	}
	
	// Create new limiter
	// rate.NewLimiter(r, b) creates a limiter that allows r events per second
	// with a burst size of b (allows some burstiness)
	newLimiter := rate.NewLimiter(rate.Limit(f.requestsPerSecond), 1)
	
	// LoadOrStore handles the race condition where two goroutines might
	// try to create a limiter for the same domain simultaneously
	actual, _ := f.rateLimiters.LoadOrStore(domain, newLimiter)
	return actual.(*rate.Limiter)
}

// FetchResult contains the raw fetch results before processing.
type FetchResult struct {
	Body       []byte
	StatusCode int
	FinalURL   string // After redirects
}

// Fetch retrieves a URL with rate limiting and context support.
//
// The context parameter is crucial - it allows the caller to cancel the request.
// This is Go's equivalent to "cooperative cancellation" in C++.
// Always pass a context and always check ctx.Err().
func (f *Fetcher) Fetch(ctx context.Context, urlStr string) (*FetchResult, error) {
	// Parse URL to extract domain for rate limiting
	parsedURL, err := url.Parse(urlStr)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	
	// Wait for rate limiter
	// This blocks until we're allowed to make a request to this domain
	limiter := f.getRateLimiter(parsedURL.Host)
	if err := limiter.Wait(ctx); err != nil {
		return nil, fmt.Errorf("rate limit wait cancelled: %w", err)
	}
	
	// Create request with context
	// The context allows cancellation to propagate to the HTTP request
	req, err := http.NewRequestWithContext(ctx, "GET", urlStr, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}
	
	// Set headers
	req.Header.Set("User-Agent", f.userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	
	// Perform request
	resp, err := f.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	
	// Read body with size limit (prevent memory exhaustion from huge pages)
	const maxBodySize = 10 * 1024 * 1024 // 10MB
	limitedReader := io.LimitReader(resp.Body, maxBodySize)
	
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		return nil, fmt.Errorf("failed to read body: %w", err)
	}
	
	return &FetchResult{
		Body:       body,
		StatusCode: resp.StatusCode,
		FinalURL:   resp.Request.URL.String(),
	}, nil
}

// ParseHTML extracts the title and links from HTML content.
// Returns the page title and a slice of absolute URLs found on the page.
func (f *Fetcher) ParseHTML(baseURL string, body []byte) (title string, links []string, err error) {
	// Parse base URL for resolving relative links
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", nil, fmt.Errorf("invalid base URL: %w", err)
	}
	
	// Parse HTML
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return "", nil, fmt.Errorf("failed to parse HTML: %w", err)
	}
	
	// Track seen links to avoid duplicates within the same page
	seenLinks := make(map[string]struct{})
	
	// Recursive function to traverse the HTML tree
	// In Go, we often use closures for tree traversal
	var traverse func(*html.Node)
	traverse = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				// Extract title text
				if n.FirstChild != nil && n.FirstChild.Type == html.TextNode {
					title = strings.TrimSpace(n.FirstChild.Data)
				}
				
			case "a":
				// Extract href attribute
				for _, attr := range n.Attr {
					if attr.Key == "href" {
						link := f.resolveURL(base, attr.Val)
						if link != "" {
							if _, seen := seenLinks[link]; !seen {
								seenLinks[link] = struct{}{}
								links = append(links, link)
							}
						}
						break
					}
				}
			}
		}
		
		// Recurse into children
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			traverse(c)
		}
	}
	
	traverse(doc)
	return title, links, nil
}

// resolveURL converts a potentially relative URL to an absolute URL.
// Filters out non-HTTP(S) URLs and fragments.
func (f *Fetcher) resolveURL(base *url.URL, href string) string {
	// Skip empty, javascript:, mailto:, etc.
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "#") ||
		strings.HasPrefix(href, "javascript:") ||
		strings.HasPrefix(href, "mailto:") ||
		strings.HasPrefix(href, "tel:") {
		return ""
	}
	
	// Parse the href
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	
	// Resolve against base URL
	resolved := base.ResolveReference(parsed)
	
	// Only allow HTTP(S)
	if resolved.Scheme != "http" && resolved.Scheme != "https" {
		return ""
	}
	
	// Remove fragment (anchors)
	resolved.Fragment = ""
	
	return resolved.String()
}

// FetchAndParse combines fetching and parsing into a single operation.
// This is the main entry point used by workers.
func (f *Fetcher) FetchAndParse(ctx context.Context, urlStr string) (*types.CrawlResult, error) {
	startTime := time.Now()
	
	result := &types.CrawlResult{
		URL:       urlStr,
		Timestamp: startTime,
	}
	
	// Fetch the page
	fetchResult, err := f.Fetch(ctx, urlStr)
	if err != nil {
		result.Error = err
		result.Duration = time.Since(startTime)
		return result, err
	}
	
	result.StatusCode = fetchResult.StatusCode
	result.ContentLength = int64(len(fetchResult.Body))
	
	// Only parse HTML for successful responses
	if fetchResult.StatusCode >= 200 && fetchResult.StatusCode < 300 {
		title, links, parseErr := f.ParseHTML(fetchResult.FinalURL, fetchResult.Body)
		if parseErr != nil {
			result.Error = parseErr
		} else {
			result.Title = title
			result.Links = links
		}
	}
	
	result.Duration = time.Since(startTime)
	return result, nil
}
