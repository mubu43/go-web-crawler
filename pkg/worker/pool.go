// Package worker implements the worker pool pattern for concurrent crawling.
//
// # Worker Pool Pattern
//
// This is one of Go's most powerful concurrency patterns. Instead of spawning
// a new goroutine for each task (which could lead to resource exhaustion),
// we create a fixed number of long-running worker goroutines that pull jobs
// from a shared channel.
//
// # C++ Comparison
//
// In C++, you'd typically implement this with:
//   - std::vector<std::thread> for the worker threads
//   - std::queue<Job> protected by std::mutex + std::condition_variable
//   - Complex shutdown logic with atomic flags
//
// In Go, this is dramatically simpler:
//   - Goroutines are lightweight (2KB stack vs ~1MB for threads)
//   - Channels replace the mutex+condvar queue pattern
//   - Context cancellation handles shutdown gracefully
//   - The select statement handles multiple channel operations
//
// # Channel Architecture
//
//	┌─────────────┐     jobs      ┌──────────┐    results    ┌────────────┐
//	│   Crawler   │──────────────►│ Workers  │───────────────►│ Aggregator │
//	│   (main)    │   (buffered)  │  (pool)  │   (buffered)  │            │
//	└─────────────┘               └──────────┘                └────────────┘
//	      │                             │
//	      │         context.Done()      │
//	      └─────────────────────────────┘
//	              (cancellation)
package worker

import (
	"context"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/web-crawler/pkg/fetcher"
	"github.com/web-crawler/pkg/types"
	"github.com/web-crawler/pkg/urltracker"
)

// Pool manages a fixed number of worker goroutines.
type Pool struct {
	// Configuration
	numWorkers     int
	maxConcurrency int
	maxDepth       int
	allowedDomains map[string]struct{}
	verbose        bool
	
	// Dependencies
	fetcher    *fetcher.Fetcher
	urlTracker *urltracker.URLTracker
	
	// Channels - the core of Go's concurrent communication
	// 
	// Jobs channel: buffered to allow some decoupling between producer and consumers
	// Results channel: buffered to prevent workers from blocking on sends
	jobs    chan types.CrawlJob
	results chan types.CrawlResult
	
	// Semaphore for limiting concurrent HTTP requests
	// A buffered channel makes an excellent semaphore!
	// To acquire: send to channel (blocks if full)
	// To release: receive from channel
	semaphore chan struct{}
	
	// Synchronization
	wg sync.WaitGroup
	
	// Statistics (using atomics for lock-free updates)
	activeWorkers atomic.Int32
	jobsProcessed atomic.Int64
}

// NewPool creates a new worker pool.
func NewPool(
	config *types.CrawlerConfig,
	f *fetcher.Fetcher,
	tracker *urltracker.URLTracker,
) *Pool {
	// Build allowed domains map for O(1) lookup
	allowedDomains := make(map[string]struct{})
	for _, domain := range config.AllowedDomains {
		allowedDomains[domain] = struct{}{}
	}
	
	return &Pool{
		numWorkers:     config.NumWorkers,
		maxConcurrency: config.MaxConcurrency,
		maxDepth:       config.MaxDepth,
		allowedDomains: allowedDomains,
		verbose:        config.Verbose,
		fetcher:        f,
		urlTracker:     tracker,
		
		// Buffer sizes are tuned for throughput
		// Too small: workers block on sends
		// Too large: wastes memory
		jobs:    make(chan types.CrawlJob, config.NumWorkers*2),
		results: make(chan types.CrawlResult, config.NumWorkers*2),
		
		// Semaphore limits concurrent HTTP requests
		semaphore: make(chan struct{}, config.MaxConcurrency),
	}
}

// Start launches all worker goroutines.
// Returns channels for receiving results and a function to submit jobs.
func (p *Pool) Start(ctx context.Context) (
	results <-chan types.CrawlResult,
	submit func(types.CrawlJob) bool,
) {
	// Launch workers
	for i := 0; i < p.numWorkers; i++ {
		p.wg.Add(1)
		go p.worker(ctx, i)
	}
	
	// Submit function with non-blocking send
	submit = func(job types.CrawlJob) bool {
		// Check context first
		select {
		case <-ctx.Done():
			return false
		default:
		}
		
		// Try to submit job
		select {
		case p.jobs <- job:
			return true
		case <-ctx.Done():
			return false
		}
	}
	
	return p.results, submit
}

// Stop signals all workers to stop and waits for them to finish.
// This should be called after the context is cancelled.
func (p *Pool) Stop() {
	// Close jobs channel to signal workers to stop
	close(p.jobs)
	
	// Wait for all workers to finish
	p.wg.Wait()
	
	// Close results channel to signal aggregator
	close(p.results)
}

// worker is the main worker loop - one instance per goroutine.
// This demonstrates Go's select statement for handling multiple channels.
func (p *Pool) worker(ctx context.Context, id int) {
	defer p.wg.Done()
	
	if p.verbose {
		log.Printf("[Worker %d] Started", id)
	}
	
	// Main work loop
	// The 'for' with 'range' on a channel is idiomatic Go
	// It automatically exits when the channel is closed
	for {
		select {
		case <-ctx.Done():
			// Context cancelled - shut down gracefully
			if p.verbose {
				log.Printf("[Worker %d] Shutting down: %v", id, ctx.Err())
			}
			return
			
		case job, ok := <-p.jobs:
			if !ok {
				// Jobs channel closed - no more work
				if p.verbose {
					log.Printf("[Worker %d] No more jobs, exiting", id)
				}
				return
			}
			
			// Process the job
			p.processJob(ctx, id, job)
		}
	}
}

// processJob handles a single crawl job.
func (p *Pool) processJob(ctx context.Context, workerID int, job types.CrawlJob) {
	// Skip if depth exceeded
	if job.Depth > p.maxDepth {
		return
	}
	
	// Try to mark URL as visited (atomic check-and-set)
	if !p.urlTracker.TryMark(job.URL) {
		// Already visited - skip
		return
	}
	
	// Acquire semaphore (limit concurrent HTTP requests)
	// This is the "acquire" operation of a counting semaphore
	select {
	case p.semaphore <- struct{}{}:
		// Acquired - continue
	case <-ctx.Done():
		return
	}
	
	// IMPORTANT: Ensure we release the semaphore
	// defer is Go's RAII - guaranteed to run on function exit
	defer func() {
		<-p.semaphore // Release semaphore
	}()
	
	// Track active workers
	p.activeWorkers.Add(1)
	defer p.activeWorkers.Add(-1)
	
	if p.verbose {
		log.Printf("[Worker %d] Fetching: %s (depth %d)", workerID, job.URL, job.Depth)
	}
	
	// Fetch and parse the page
	result, _ := p.fetcher.FetchAndParse(ctx, job.URL)
	result.Depth = job.Depth
	
	// Send result (with cancellation check)
	select {
	case p.results <- *result:
		// Sent successfully
	case <-ctx.Done():
		return
	}
	
	p.jobsProcessed.Add(1)
}

// Stats returns current worker pool statistics.
func (p *Pool) Stats() (activeWorkers int32, jobsProcessed int64) {
	return p.activeWorkers.Load(), p.jobsProcessed.Load()
}

// JobsChannel returns the jobs channel for direct access.
// Used by the crawler to submit new jobs discovered from results.
func (p *Pool) JobsChannel() chan<- types.CrawlJob {
	return p.jobs
}
