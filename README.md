# Go Concurrent Web Crawler

A high-concurrency web crawler demonstrating Go's powerful concurrency primitives. This project is designed as a portfolio piece for developers coming from C++ who want to understand Go's approach to concurrent programming.

## Table of Contents

1. [Quick Start](#quick-start)
2. [Project Overview](#project-overview)
3. [Architecture Deep Dive](#architecture-deep-dive)
4. [C++ to Go: Concurrency Comparison](#c-to-go-concurrency-comparison)
5. [Building From Scratch Guide](#building-from-scratch-guide)
6. [Code Flow Walkthrough](#code-flow-walkthrough)
7. [Key Go Patterns Demonstrated](#key-go-patterns-demonstrated)
8. [Configuration Options](#configuration-options)
9. [Testing](#testing)
10. [Extending the Crawler](#extending-the-crawler)

---

## Quick Start

```bash
# Clone and enter the project
cd web-crawler

# Download dependencies
go mod tidy

# Build the project
go build -o crawler ./cmd/crawler

# Run with a seed URL
./crawler -urls https://example.com -verbose

# Run with more options
./crawler -urls https://golang.org -workers 20 -depth 2 -max-urls 50 -verbose
```

### Common Usage Examples

```bash
# Basic crawl with defaults (10 workers, depth 3)
./crawler -urls https://example.com

# High-performance crawl
./crawler -urls https://example.com -workers 50 -concurrency 100

# Restrict to specific domain
./crawler -urls https://example.com -domains example.com

# Quick shallow crawl
./crawler -urls https://example.com -depth 1 -max-urls 20

# With custom output file
./crawler -urls https://example.com -output my_results.json
```

---

## Project Overview

### What This Project Demonstrates

This crawler showcases Go's concurrency strengths that would be complex to implement in C++:

| Feature | Go Implementation | C++ Equivalent |
|---------|-------------------|----------------|
| **Lightweight concurrency** | Goroutines (2KB stack) | std::thread (1MB stack) |
| **Safe communication** | Channels | std::mutex + std::condition_variable + std::queue |
| **Cancellation** | context.Context | Stop tokens (C++20) or atomic flags |
| **Synchronized map** | sync.Map | std::shared_mutex + std::unordered_map |
| **Rate limiting** | golang.org/x/time/rate | Custom implementation |
| **Select on multiple channels** | select statement | Custom polling or futures |

### Key Metrics This Crawler Can Handle

- **10,000+ URLs** with proper configuration
- **50+ concurrent workers** without memory issues
- **Graceful shutdown** on Ctrl+C with progress saving
- **Per-domain rate limiting** to be a good citizen

---

## Architecture Deep Dive

### High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                              MAIN GOROUTINE                                  │
│                                                                             │
│  ┌─────────────┐    ┌─────────────┐    ┌─────────────┐    ┌─────────────┐  │
│  │   Config    │───►│   Crawler   │───►│   Signal    │───►│   Context   │  │
│  │   Parser    │    │   Factory   │    │   Handler   │    │   Creator   │  │
│  └─────────────┘    └─────────────┘    └─────────────┘    └─────────────┘  │
│                            │                                      │         │
│                            ▼                                      ▼         │
│  ┌─────────────────────────────────────────────────────────────────────┐   │
│  │                         WORKER POOL                                  │   │
│  │                                                                      │   │
│  │   ┌─────────┐  ┌─────────┐  ┌─────────┐  ┌─────────┐  ┌─────────┐  │   │
│  │   │Worker 0 │  │Worker 1 │  │Worker 2 │  │   ...   │  │Worker N │  │   │
│  │   └────┬────┘  └────┬────┘  └────┬────┘  └────┬────┘  └────┬────┘  │   │
│  │        │            │            │            │            │        │   │
│  │        └────────────┴────────────┴────────────┴────────────┘        │   │
│  │                              │                                       │   │
│  │                              ▼                                       │   │
│  │   ┌──────────────────────────────────────────────────────────────┐  │   │
│  │   │                    SEMAPHORE (Buffered Channel)               │  │   │
│  │   │                  Limits concurrent HTTP requests              │  │   │
│  │   └──────────────────────────────────────────────────────────────┘  │   │
│  └─────────────────────────────────────────────────────────────────────┘   │
│                                                                             │
│        ▲ Jobs Channel                              Results Channel ▼        │
│        │ (buffered)                                    (buffered)  │        │
│        │                                                           │        │
│  ┌─────┴─────────────────────────────────────────────────────────────────┐ │
│  │                          AGGREGATOR                                    │ │
│  │                                                                        │ │
│  │   ┌─────────────┐    ┌─────────────┐    ┌─────────────┐               │ │
│  │   │   Results   │───►│     URL     │───►│   Submit    │───► Jobs      │ │
│  │   │   Storage   │    │   Tracker   │    │   New Jobs  │     Channel   │ │
│  │   └─────────────┘    │ (sync.Map)  │    └─────────────┘               │ │
│  │                      └─────────────┘                                   │ │
│  └───────────────────────────────────────────────────────────────────────┘ │
└─────────────────────────────────────────────────────────────────────────────┘
```

### Component Responsibilities

| Component | Responsibility | Key Go Features Used |
|-----------|---------------|---------------------|
| **types** | Data structures | Struct definitions, interfaces |
| **urltracker** | Thread-safe visited URL tracking | sync.Map, atomic counters |
| **fetcher** | HTTP requests + HTML parsing | http.Client, rate.Limiter, context |
| **worker** | Worker pool management | Goroutines, channels, select, WaitGroup |
| **crawler** | Orchestration | Context cancellation, signal handling |

### Channel Architecture

```
                    JOBS CHANNEL                    RESULTS CHANNEL
                   (buffered: N*2)                  (buffered: N*2)
                         │                                │
        ┌────────────────┼────────────────┐              │
        │                │                │              │
        ▼                ▼                ▼              │
   ┌─────────┐     ┌─────────┐     ┌─────────┐          │
   │Worker 1 │     │Worker 2 │     │Worker 3 │          │
   └────┬────┘     └────┬────┘     └────┬────┘          │
        │                │                │              │
        └────────────────┼────────────────┘              │
                         │                               │
                         └───────────────────────────────┘
                                         │
                                         ▼
                                   ┌───────────┐
                                   │ Aggregator│
                                   └───────────┘
```

---

## C++ to Go: Concurrency Comparison

### Thread Pool: C++ vs Go

**C++ Approach:**
```cpp
class ThreadPool {
    std::vector<std::thread> workers;
    std::queue<std::function<void()>> tasks;
    std::mutex queue_mutex;
    std::condition_variable condition;
    std::atomic<bool> stop{false};
    
public:
    void enqueue(std::function<void()> task) {
        {
            std::unique_lock<std::mutex> lock(queue_mutex);
            tasks.push(std::move(task));
        }
        condition.notify_one();
    }
    
    void worker_loop() {
        while (!stop) {
            std::function<void()> task;
            {
                std::unique_lock<std::mutex> lock(queue_mutex);
                condition.wait(lock, [this] { 
                    return stop || !tasks.empty(); 
                });
                if (stop && tasks.empty()) return;
                task = std::move(tasks.front());
                tasks.pop();
            }
            task();
        }
    }
};
```

**Go Approach (this project):**
```go
// Jobs and results are channels - no explicit locking needed
jobs := make(chan Job, bufferSize)
results := make(chan Result, bufferSize)

// Workers are goroutines - lightweight, managed by runtime
for i := 0; i < numWorkers; i++ {
    go func() {
        for job := range jobs {  // Automatically handles synchronization
            result := process(job)
            results <- result
        }
    }()
}
```

### Key Philosophy Difference

> **C++:** "Protect shared memory with locks"
> 
> **Go:** "Don't communicate by sharing memory; share memory by communicating."

This means:
- C++: Multiple threads access shared data structures protected by mutexes
- Go: Goroutines send data through channels; no shared mutable state

### Semaphore Implementation

**C++ (using counting semaphore):**
```cpp
std::counting_semaphore<20> sem(20);

void worker() {
    sem.acquire();           // Block if count == 0
    defer { sem.release(); } // No defer in C++, need RAII wrapper
    // do work
}
```

**Go (using buffered channel):**
```go
semaphore := make(chan struct{}, 20)  // Buffer size = max count

func worker() {
    semaphore <- struct{}{}  // "Acquire" - blocks if buffer full
    defer func() { 
        <-semaphore          // "Release" - always runs on exit
    }()
    // do work
}
```

---

## Building From Scratch Guide

This section explains how to build a project like this from scratch, the decisions to make, and the order to implement components.

### Step 1: Project Structure Setup

```bash
mkdir -p web-crawler/{cmd/crawler,pkg/{types,urltracker,fetcher,worker,crawler}}
cd web-crawler
go mod init github.com/web-crawler
```

**Directory Structure:**
```
web-crawler/
├── cmd/
│   └── crawler/
│       └── main.go          # Entry point, CLI handling
├── pkg/
│   ├── types/
│   │   └── types.go         # Shared data structures
│   ├── urltracker/
│   │   └── tracker.go       # Thread-safe URL tracking
│   ├── fetcher/
│   │   └── fetcher.go       # HTTP + HTML parsing
│   ├── worker/
│   │   └── pool.go          # Worker pool pattern
│   └── crawler/
│       └── crawler.go       # Main orchestrator
├── go.mod
├── go.sum
└── README.md
```

### Step 2: Define Data Structures (types package)

**Build this first because everything else depends on it.**

Key decisions:
1. **CrawlJob**: What information does a worker need to process a URL?
   - URL string
   - Depth (to limit recursion)

2. **CrawlResult**: What information comes back from crawling?
   - URL, title, links found
   - Status code, timing, errors

3. **CrawlerConfig**: What's configurable?
   - Concurrency settings (workers, max concurrent requests)
   - Limits (depth, max URLs)
   - Timing (timeouts, rate limits)

### Step 3: Build URL Tracker (urltracker package)

**Build this second - it's independent and simple.**

Key decisions:
1. **sync.Map vs mutex+map**: sync.Map is better for "write once, read many" patterns
2. **Atomic check-and-set**: `TryMark()` must be atomic to prevent duplicate crawls

```go
// The key method - must be atomic
func (t *URLTracker) TryMark(url string) bool {
    _, loaded := t.visited.LoadOrStore(url, struct{}{})
    return !loaded  // true if newly added
}
```

### Step 4: Build Fetcher (fetcher package)

**Build this third - independent of concurrency logic.**

Key decisions:
1. **Per-domain rate limiting**: Use golang.org/x/time/rate with sync.Map for limiters
2. **Context support**: Every blocking operation should respect context cancellation
3. **HTML parsing**: Use golang.org/x/net/html for proper parsing

```go
// Rate limiter pattern
func (f *Fetcher) getRateLimiter(domain string) *rate.Limiter {
    if limiter, ok := f.rateLimiters.Load(domain); ok {
        return limiter.(*rate.Limiter)
    }
    newLimiter := rate.NewLimiter(rate.Limit(f.rps), 1)
    actual, _ := f.rateLimiters.LoadOrStore(domain, newLimiter)
    return actual.(*rate.Limiter)
}
```

### Step 5: Build Worker Pool (worker package)

**Build this fourth - this is the concurrency heart.**

Key decisions:
1. **Fixed pool size**: Don't spawn a goroutine per URL - use a fixed pool
2. **Buffered channels**: Allow some decoupling between producers and consumers
3. **Semaphore pattern**: Use buffered channel to limit concurrent HTTP requests
4. **Select statement**: Handle multiple channels (jobs, cancellation)

```go
// The worker loop - demonstrates select and channel range
func (p *Pool) worker(ctx context.Context, id int) {
    defer p.wg.Done()
    
    for {
        select {
        case <-ctx.Done():
            return  // Cancellation
        case job, ok := <-p.jobs:
            if !ok {
                return  // Channel closed
            }
            p.processJob(ctx, job)
        }
    }
}
```

### Step 6: Build Crawler Orchestrator (crawler package)

**Build this fifth - ties everything together.**

Key decisions:
1. **Context with cancellation**: Create root context, pass to all goroutines
2. **Signal handling**: Catch Ctrl+C, trigger graceful shutdown
3. **Result aggregation**: Collect results, discover new URLs, submit new jobs

```go
// Signal handling pattern
func (c *Crawler) setupSignalHandler() {
    sigChan := make(chan os.Signal, 1)
    signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
    
    go func() {
        <-sigChan
        log.Println("Shutting down gracefully...")
        c.cancel()  // Cancel context - propagates everywhere
    }()
}
```

### Step 7: Build CLI (main package)

**Build this last - just wires everything together.**

Use the standard library `flag` package for argument parsing.

### Linking Components Together

The initialization order in `main()`:

```go
// 1. Parse CLI flags into config
config := parseFlags()

// 2. Create crawler (which creates all sub-components)
c := crawler.New(config)
//     └─> Creates urltracker.New()
//     └─> Creates fetcher.New(config)
//     └─> Creates worker.NewPool(config, fetcher, tracker)
//     └─> Creates context with cancellation

// 3. Run (blocks until complete)
c.Run()
//     └─> Sets up signal handler
//     └─> Starts worker pool
//     └─> Submits seed URLs
//     └─> Starts aggregator goroutine
//     └─> Starts progress reporter goroutine
//     └─> Waits for completion
//     └─> Saves results
```

---

## Code Flow Walkthrough

### Startup Sequence

```
1. main() starts
   │
   ├─► parseFlags() → CrawlerConfig
   │
   ├─► crawler.New(config)
   │   ├─► urltracker.New()
   │   ├─► fetcher.New(config)
   │   ├─► context.WithCancel(context.Background())
   │   └─► worker.NewPool(config, fetcher, tracker)
   │
   └─► crawler.Run()
       ├─► setupSignalHandler()  [spawns goroutine]
       ├─► workerPool.Start(ctx)
       │   └─► [spawns N worker goroutines]
       ├─► Submit seed URLs to jobs channel
       ├─► aggregateResults()    [spawns goroutine]
       ├─► reportProgress()      [spawns goroutine]
       └─► Wait for completion
```

### Request Flow (Single URL)

```
1. Job arrives on jobs channel
   │
2. Worker picks up job via select
   │
3. Check depth limit
   │
4. TryMark URL in urltracker (atomic)
   │   ├─► Already visited? Skip
   │   └─► Newly marked? Continue
   │
5. Acquire semaphore (blocks if at limit)
   │
6. fetcher.FetchAndParse(ctx, url)
   │   ├─► Get/create rate limiter for domain
   │   ├─► Wait for rate limiter
   │   ├─► Create HTTP request with context
   │   ├─► Execute request
   │   ├─► Parse HTML for title and links
   │   └─► Return CrawlResult
   │
7. Release semaphore
   │
8. Send result to results channel
   │
9. Aggregator receives result
   │   ├─► Store in results slice
   │   ├─► Update statistics
   │   ├─► For each discovered link:
   │   │   └─► Submit as new job (if depth < max)
   │   └─► Check if max URLs reached
```

### Shutdown Sequence

```
1. Trigger (Ctrl+C, timeout, or max URLs)
   │
2. cancel() called on context
   │
3. All goroutines see ctx.Done()
   │   ├─► Workers: exit select loop
   │   ├─► Aggregator: exit main loop
   │   └─► Progress reporter: exit ticker loop
   │
4. workerPool.Stop()
   │   ├─► close(jobs) → workers finish
   │   ├─► wg.Wait() → wait for all workers
   │   └─► close(results) → aggregator finishes
   │
5. saveResults() → write to JSON file
   │
6. printFinalStats()
```

---

## Key Go Patterns Demonstrated

### 1. Buffered Channel as Semaphore

```go
// Create semaphore with capacity 20
semaphore := make(chan struct{}, 20)

// Acquire (blocks when 20 goroutines already holding)
semaphore <- struct{}{}

// Release (always succeeds)
<-semaphore
```

### 2. sync.WaitGroup for Coordination

```go
var wg sync.WaitGroup

for i := 0; i < numWorkers; i++ {
    wg.Add(1)
    go func() {
        defer wg.Done()
        // work...
    }()
}

wg.Wait() // Block until all workers done
```

### 3. Select for Multiple Channels

```go
select {
case <-ctx.Done():
    // Cancellation
    return

case job := <-jobs:
    // Got a job
    process(job)

case <-time.After(5 * time.Second):
    // Timeout
    log.Println("No jobs for 5 seconds")
}
```

### 4. Context for Cancellation

```go
// Create cancellable context
ctx, cancel := context.WithCancel(context.Background())

// Pass to all goroutines
go worker(ctx)
go anotherWorker(ctx)

// Cancel all at once
cancel() // All goroutines see ctx.Done()
```

### 5. defer for Cleanup (RAII-like)

```go
func processJob() {
    semaphore <- struct{}{} // Acquire
    defer func() {
        <-semaphore         // Release - ALWAYS runs
    }()
    
    // Even if panic or early return, defer runs
    doWork()
}
```

### 6. Atomic Operations

```go
var counter atomic.Int64

// Safe concurrent increment
counter.Add(1)

// Safe concurrent read
value := counter.Load()
```

---

## Configuration Options

| Flag | Default | Description |
|------|---------|-------------|
| `-urls` | (required) | Comma-separated seed URLs |
| `-workers` | 10 | Number of worker goroutines |
| `-concurrency` | 20 | Max concurrent HTTP requests |
| `-depth` | 3 | Maximum crawl depth |
| `-max-urls` | 1000 | Maximum URLs to crawl |
| `-timeout` | 10s | HTTP request timeout |
| `-crawl-timeout` | 5m | Overall crawl timeout |
| `-rate-limit` | 100ms | Min time between same-domain requests |
| `-domains` | (all) | Comma-separated allowed domains |
| `-output` | crawl_results.json | Output file path |
| `-verbose` | false | Enable verbose logging |

---

## Testing

### Run Tests

```bash
# Run all tests
go test ./...

# Run with verbose output
go test -v ./...

# Run with coverage
go test -cover ./...

# Run specific package tests
go test -v ./pkg/urltracker/...
```

### Manual Testing

```bash
# Test with a simple site
./crawler -urls https://example.com -depth 1 -verbose

# Test rate limiting (watch request timing)
./crawler -urls https://httpbin.org/links/10 -rate-limit 1s -verbose

# Test graceful shutdown (press Ctrl+C during crawl)
./crawler -urls https://golang.org -depth 3 -verbose
```

---

## Extending the Crawler

### Adding robots.txt Support

1. Create `pkg/robots/robots.go`
2. Fetch and parse `/robots.txt` for each domain
3. Check before each request in `fetcher.Fetch()`

### Adding Persistent State

1. Save progress periodically to disk
2. Load on startup to resume crawls

### Adding Metrics Export

1. Create `/metrics` HTTP endpoint
2. Export Prometheus-compatible metrics
3. Track latency histograms, error rates

### Adding Distributed Crawling

1. Replace local channels with message queue (Redis, RabbitMQ)
2. Run multiple crawler instances
3. Use distributed URL tracker (Redis SET)

---

## License

MIT License - See LICENSE file for details.

---

## Contributing

1. Fork the repository
2. Create a feature branch
3. Add tests for new functionality
4. Submit a pull request

---

*This project was created as an educational resource for C++ developers learning Go's concurrency patterns.*
