// Package types defines the core data structures used throughout the crawler.
// These types are designed to be passed through channels between goroutines,
// following Go's philosophy of "share memory by communicating."
package types

import (
	"time"
)

// CrawlJob represents a unit of work to be processed by a worker.
// In C++ terms, think of this as a struct that would be pushed onto a thread-safe queue.
// In Go, we send these through channels instead.
type CrawlJob struct {
	URL   string // The URL to crawl
	Depth int    // Current depth in the crawl tree (to limit recursion)
}

// CrawlResult represents the outcome of processing a single URL.
// Workers send these back to the aggregator through a results channel.
type CrawlResult struct {
	URL           string        // The URL that was crawled
	Title         string        // Page title extracted from HTML
	Links         []string      // All links found on the page
	Depth         int           // Depth at which this page was found
	StatusCode    int           // HTTP status code
	ContentLength int64         // Size of the response body
	Duration      time.Duration // Time taken to fetch and parse
	Error         error         // Any error encountered (nil on success)
	Timestamp     time.Time     // When this result was generated
}

// CrawlerStats holds runtime statistics for the crawler.
// This is updated atomically or protected by a mutex.
type CrawlerStats struct {
	URLsQueued     int64         // Total URLs added to the queue
	URLsProcessed  int64         // Successfully processed URLs
	URLsFailed     int64         // URLs that resulted in errors
	URLsSkipped    int64         // URLs skipped (already visited, etc.)
	BytesDownloaded int64        // Total bytes downloaded
	StartTime      time.Time     // When crawling started
	EndTime        time.Time     // When crawling finished
	ActiveWorkers  int32         // Currently active workers
}

// CrawlerConfig holds all configuration options for the crawler.
// This allows for easy customization without modifying core logic.
type CrawlerConfig struct {
	// Concurrency settings
	NumWorkers     int           // Size of the worker pool
	MaxConcurrency int           // Maximum concurrent HTTP requests (semaphore size)
	
	// Crawl limits
	MaxDepth       int           // Maximum depth to crawl
	MaxURLs        int           // Maximum total URLs to process
	
	// Timing settings
	RequestTimeout time.Duration // Timeout for individual HTTP requests
	CrawlTimeout   time.Duration // Overall timeout for the entire crawl
	RateLimit      time.Duration // Minimum time between requests to same domain
	
	// Behavior settings
	UserAgent      string        // User-Agent header for requests
	AllowedDomains []string      // If set, only crawl these domains
	SeedURLs       []string      // Starting URLs for the crawl
	
	// Output settings
	OutputFile     string        // File to save results
	Verbose        bool          // Enable verbose logging
}

// DefaultConfig returns a sensible default configuration.
func DefaultConfig() *CrawlerConfig {
	return &CrawlerConfig{
		NumWorkers:     10,
		MaxConcurrency: 20,
		MaxDepth:       3,
		MaxURLs:        1000,
		RequestTimeout: 10 * time.Second,
		CrawlTimeout:   5 * time.Minute,
		RateLimit:      100 * time.Millisecond,
		UserAgent:      "GoCrawler/1.0 (Educational Project)",
		AllowedDomains: nil, // Empty means allow all
		SeedURLs:       nil,
		OutputFile:     "crawl_results.json",
		Verbose:        false,
	}
}
