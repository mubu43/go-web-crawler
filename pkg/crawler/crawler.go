// Package crawler is the main orchestrator that ties all components together.
//
// # Architecture Overview
//
// The crawler follows a pipeline architecture:
//
//	1. Seeds → Jobs Channel → Workers → Results Channel → Aggregator
//	                ↑                          │
//	                └──── New URLs discovered ─┘
//
// # Key Concurrency Patterns Used
//
//   - Worker Pool: Fixed number of workers processing jobs from a channel
//   - Pipeline: Data flows through stages via channels
//   - Fan-out/Fan-in: Jobs fan out to workers, results fan back in
//   - Cancellation: Context propagates cancellation to all goroutines
//   - Graceful Shutdown: Signal handling for clean termination
//
// # Context Usage
//
// Context is the backbone of cancellation in Go. We create a root context
// with cancellation capability and pass it to all goroutines. When we call
// cancel(), all operations checking ctx.Done() will terminate.
//
// This is similar to a "stop token" pattern in C++20, but integrated into
// the language/standard library.
package crawler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/web-crawler/pkg/fetcher"
	"github.com/web-crawler/pkg/types"
	"github.com/web-crawler/pkg/urltracker"
	"github.com/web-crawler/pkg/worker"
)

// Crawler is the main orchestrator that coordinates all crawling operations.
type Crawler struct {
	config     *types.CrawlerConfig
	fetcher    *fetcher.Fetcher
	urlTracker *urltracker.URLTracker
	workerPool *worker.Pool
	
	// Results storage
	results    []types.CrawlResult
	resultsMu  sync.Mutex
	
	// Statistics
	stats types.CrawlerStats
	
	// Control
	ctx    context.Context
	cancel context.CancelFunc
	
	// Flags
	running atomic.Bool
}

// New creates a new Crawler with the given configuration.
func New(config *types.CrawlerConfig) *Crawler {
	// Create URL tracker
	tracker := urltracker.New()
	
	// Create fetcher
	f := fetcher.New(config)
	
	// Create context with cancellation
	// This is the "root" context that controls all goroutines
	ctx, cancel := context.WithCancel(context.Background())
	
	// Apply overall timeout if configured
	if config.CrawlTimeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), config.CrawlTimeout)
	}
	
	// Create worker pool
	pool := worker.NewPool(config, f, tracker)
	
	return &Crawler{
		config:     config,
		fetcher:    f,
		urlTracker: tracker,
		workerPool: pool,
		results:    make([]types.CrawlResult, 0),
		ctx:        ctx,
		cancel:     cancel,
	}
}

// Run starts the crawler and blocks until completion.
// This is the main entry point.
func (c *Crawler) Run() error {
	if !c.running.CompareAndSwap(false, true) {
		return fmt.Errorf("crawler is already running")
	}
	defer c.running.Store(false)
	
	c.stats.StartTime = time.Now()
	
	log.Println("=== Go Web Crawler Starting ===")
	log.Printf("Workers: %d, Max Concurrent Requests: %d", c.config.NumWorkers, c.config.MaxConcurrency)
	log.Printf("Max Depth: %d, Max URLs: %d", c.config.MaxDepth, c.config.MaxURLs)
	
	// Set up signal handling for graceful shutdown
	// This is how we catch Ctrl+C
	c.setupSignalHandler()
	
	// Start worker pool
	results, submit := c.workerPool.Start(c.ctx)
	
	// Submit seed URLs
	for _, seedURL := range c.config.SeedURLs {
		if !submit(types.CrawlJob{URL: seedURL, Depth: 0}) {
			break
		}
		atomic.AddInt64(&c.stats.URLsQueued, 1)
	}
	
	// Start result aggregator goroutine
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.aggregateResults(results, submit)
	}()
	
	// Start progress reporter
	wg.Add(1)
	go func() {
		defer wg.Done()
		c.reportProgress()
	}()
	
	// Wait for aggregator and reporter to finish
	wg.Wait()
	
	// Stop worker pool
	c.workerPool.Stop()
	
	c.stats.EndTime = time.Now()
	
	// Save results
	if err := c.saveResults(); err != nil {
		log.Printf("Warning: Failed to save results: %v", err)
	}
	
	// Print final statistics
	c.printFinalStats()
	
	return nil
}

// setupSignalHandler sets up OS signal handling for graceful shutdown.
// This demonstrates Go's channel-based signal handling.
func (c *Crawler) setupSignalHandler() {
	// Create a channel to receive OS signals
	sigChan := make(chan os.Signal, 1)
	
	// Register for SIGINT (Ctrl+C) and SIGTERM
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	
	// Launch goroutine to handle signals
	go func() {
		select {
		case sig := <-sigChan:
			log.Printf("\nReceived signal %v, initiating graceful shutdown...", sig)
			c.cancel() // Cancel the context, which propagates to all goroutines
			
		case <-c.ctx.Done():
			// Context already cancelled elsewhere
		}
	}()
}

// aggregateResults collects results from workers and discovers new URLs.
// This is the "fan-in" part of the pipeline.
func (c *Crawler) aggregateResults(results <-chan types.CrawlResult, submit func(types.CrawlJob) bool) {
	for {
		select {
		case <-c.ctx.Done():
			return
			
		case result, ok := <-results:
			if !ok {
				return // Channel closed
			}
			
			// Process the result
			c.processResult(result, submit)
			
			// Check if we've hit the URL limit
			if c.config.MaxURLs > 0 && atomic.LoadInt64(&c.stats.URLsProcessed) >= int64(c.config.MaxURLs) {
				log.Println("Reached maximum URL limit, stopping...")
				c.cancel()
				return
			}
		}
	}
}

// processResult handles a single crawl result.
func (c *Crawler) processResult(result types.CrawlResult, submit func(types.CrawlJob) bool) {
	// Store result
	c.resultsMu.Lock()
	c.results = append(c.results, result)
	c.resultsMu.Unlock()
	
	// Update statistics
	if result.Error != nil {
		atomic.AddInt64(&c.stats.URLsFailed, 1)
		if c.config.Verbose {
			log.Printf("Error crawling %s: %v", result.URL, result.Error)
		}
	} else {
		atomic.AddInt64(&c.stats.URLsProcessed, 1)
		atomic.AddInt64(&c.stats.BytesDownloaded, result.ContentLength)
		
		if c.config.Verbose {
			log.Printf("Crawled: %s (%d links found)", result.URL, len(result.Links))
		}
	}
	
	// Submit discovered links as new jobs
	newDepth := result.Depth + 1
	if newDepth <= c.config.MaxDepth {
		for _, link := range result.Links {
			// Check if link is allowed
			if !c.isAllowedURL(link) {
				continue
			}
			
			// Submit as new job (non-blocking)
			if submit(types.CrawlJob{URL: link, Depth: newDepth}) {
				atomic.AddInt64(&c.stats.URLsQueued, 1)
			}
		}
	}
}

// isAllowedURL checks if a URL is allowed to be crawled.
func (c *Crawler) isAllowedURL(urlStr string) bool {
	// If no domain restrictions, allow all
	if len(c.config.AllowedDomains) == 0 {
		return true
	}
	
	parsed, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	
	// Check against allowed domains
	for _, domain := range c.config.AllowedDomains {
		if parsed.Host == domain || parsed.Host == "www."+domain {
			return true
		}
	}
	
	return false
}

// reportProgress periodically logs progress.
func (c *Crawler) reportProgress() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			processed := atomic.LoadInt64(&c.stats.URLsProcessed)
			failed := atomic.LoadInt64(&c.stats.URLsFailed)
			queued := atomic.LoadInt64(&c.stats.URLsQueued)
			bytes := atomic.LoadInt64(&c.stats.BytesDownloaded)
			active, _ := c.workerPool.Stats()
			
			elapsed := time.Since(c.stats.StartTime)
			rate := float64(processed) / elapsed.Seconds()
			
			log.Printf("Progress: %d processed, %d failed, %d queued, %d active workers, %.2f URLs/sec, %.2f MB downloaded",
				processed, failed, queued, active, rate, float64(bytes)/1024/1024)
		}
	}
}

// saveResults saves crawl results to a JSON file.
func (c *Crawler) saveResults() error {
	c.resultsMu.Lock()
	defer c.resultsMu.Unlock()
	
	file, err := os.Create(c.config.OutputFile)
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	defer file.Close()
	
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	
	// Create output structure
	output := struct {
		Stats   types.CrawlerStats   `json:"stats"`
		Results []types.CrawlResult  `json:"results"`
	}{
		Stats:   c.stats,
		Results: c.results,
	}
	
	if err := encoder.Encode(output); err != nil {
		return fmt.Errorf("failed to encode results: %w", err)
	}
	
	log.Printf("Results saved to %s", c.config.OutputFile)
	return nil
}

// printFinalStats prints final crawl statistics.
func (c *Crawler) printFinalStats() {
	elapsed := c.stats.EndTime.Sub(c.stats.StartTime)
	processed := atomic.LoadInt64(&c.stats.URLsProcessed)
	failed := atomic.LoadInt64(&c.stats.URLsFailed)
	bytes := atomic.LoadInt64(&c.stats.BytesDownloaded)
	
	log.Println("\n=== Crawl Complete ===")
	log.Printf("Duration: %v", elapsed.Round(time.Millisecond))
	log.Printf("URLs Processed: %d", processed)
	log.Printf("URLs Failed: %d", failed)
	log.Printf("Data Downloaded: %.2f MB", float64(bytes)/1024/1024)
	if elapsed.Seconds() > 0 {
		log.Printf("Average Rate: %.2f URLs/sec", float64(processed)/elapsed.Seconds())
	}
}

// Stop initiates a graceful shutdown of the crawler.
func (c *Crawler) Stop() {
	c.cancel()
}

// Stats returns the current crawl statistics.
func (c *Crawler) Stats() types.CrawlerStats {
	stats := c.stats
	stats.URLsProcessed = atomic.LoadInt64(&c.stats.URLsProcessed)
	stats.URLsFailed = atomic.LoadInt64(&c.stats.URLsFailed)
	stats.URLsQueued = atomic.LoadInt64(&c.stats.URLsQueued)
	stats.BytesDownloaded = atomic.LoadInt64(&c.stats.BytesDownloaded)
	return stats
}
