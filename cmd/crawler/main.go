// Package main is the entry point for the web crawler.
//
// This demonstrates Go's approach to CLI applications:
//   - Flag parsing with the standard library
//   - Clean separation between CLI handling and core logic
//   - Error handling patterns
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/web-crawler/pkg/crawler"
	"github.com/web-crawler/pkg/types"
)

// Version information (typically set at build time)
var (
	version = "1.0.0"
	commit  = "development"
)

func main() {
	// Set up logging
	log.SetFlags(log.Ldate | log.Ltime | log.Lmicroseconds)
	
	// Parse command-line flags
	config, err := parseFlags()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		flag.Usage()
		os.Exit(1)
	}
	
	// Validate configuration
	if err := validateConfig(config); err != nil {
		fmt.Fprintf(os.Stderr, "Configuration error: %v\n", err)
		os.Exit(1)
	}
	
	// Create and run crawler
	c := crawler.New(config)
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Crawler error: %v\n", err)
		os.Exit(1)
	}
}

// parseFlags parses command-line arguments into a CrawlerConfig.
func parseFlags() (*types.CrawlerConfig, error) {
	config := types.DefaultConfig()
	
	// Define flags
	var seedURLs, allowedDomains string
	var showVersion bool
	
	// Concurrency flags
	flag.IntVar(&config.NumWorkers, "workers", config.NumWorkers,
		"Number of worker goroutines")
	flag.IntVar(&config.MaxConcurrency, "concurrency", config.MaxConcurrency,
		"Maximum concurrent HTTP requests")
	
	// Crawl limit flags
	flag.IntVar(&config.MaxDepth, "depth", config.MaxDepth,
		"Maximum crawl depth")
	flag.IntVar(&config.MaxURLs, "max-urls", config.MaxURLs,
		"Maximum URLs to crawl (0 = unlimited)")
	
	// Timing flags
	flag.DurationVar(&config.RequestTimeout, "timeout", config.RequestTimeout,
		"Timeout for individual HTTP requests")
	flag.DurationVar(&config.CrawlTimeout, "crawl-timeout", config.CrawlTimeout,
		"Overall timeout for the entire crawl (0 = unlimited)")
	flag.DurationVar(&config.RateLimit, "rate-limit", config.RateLimit,
		"Minimum time between requests to same domain")
	
	// Behavior flags
	flag.StringVar(&config.UserAgent, "user-agent", config.UserAgent,
		"User-Agent header for requests")
	flag.StringVar(&seedURLs, "urls", "",
		"Comma-separated list of seed URLs to start crawling")
	flag.StringVar(&allowedDomains, "domains", "",
		"Comma-separated list of allowed domains (empty = all)")
	
	// Output flags
	flag.StringVar(&config.OutputFile, "output", config.OutputFile,
		"Output file for crawl results (JSON)")
	flag.BoolVar(&config.Verbose, "verbose", config.Verbose,
		"Enable verbose logging")
	
	// Meta flags
	flag.BoolVar(&showVersion, "version", false,
		"Show version information")
	
	// Custom usage message
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `Go Web Crawler - A high-concurrency web crawler demonstrating Go's strengths

Usage: %s [options] -urls <url1,url2,...>

Examples:
  # Crawl a single site with defaults
  %s -urls https://example.com

  # Crawl with higher concurrency and verbose output
  %s -urls https://example.com -workers 20 -concurrency 50 -verbose

  # Crawl only specific domains
  %s -urls https://example.com -domains example.com,example.org

  # Limit crawl depth and total URLs
  %s -urls https://example.com -depth 2 -max-urls 100

Options:
`, os.Args[0], os.Args[0], os.Args[0], os.Args[0], os.Args[0])
		flag.PrintDefaults()
	}
	
	// Parse flags
	flag.Parse()
	
	// Handle version flag
	if showVersion {
		fmt.Printf("Go Web Crawler version %s (commit: %s)\n", version, commit)
		os.Exit(0)
	}
	
	// Parse seed URLs
	if seedURLs != "" {
		config.SeedURLs = splitAndTrim(seedURLs)
	}
	
	// Parse allowed domains
	if allowedDomains != "" {
		config.AllowedDomains = splitAndTrim(allowedDomains)
	}
	
	return config, nil
}

// splitAndTrim splits a comma-separated string and trims whitespace.
func splitAndTrim(s string) []string {
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	
	return result
}

// validateConfig validates the crawler configuration.
func validateConfig(config *types.CrawlerConfig) error {
	// Must have at least one seed URL
	if len(config.SeedURLs) == 0 {
		return fmt.Errorf("at least one seed URL is required (-urls flag)")
	}
	
	// Validate URLs
	for _, url := range config.SeedURLs {
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
			return fmt.Errorf("invalid URL %q: must start with http:// or https://", url)
		}
	}
	
	// Validate numeric ranges
	if config.NumWorkers < 1 {
		return fmt.Errorf("workers must be at least 1")
	}
	if config.MaxConcurrency < 1 {
		return fmt.Errorf("concurrency must be at least 1")
	}
	if config.MaxDepth < 0 {
		return fmt.Errorf("depth cannot be negative")
	}
	if config.RequestTimeout < time.Second {
		return fmt.Errorf("timeout must be at least 1 second")
	}
	
	return nil
}
