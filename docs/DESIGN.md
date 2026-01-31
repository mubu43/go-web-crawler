# Design Document: High-Concurrency Web Crawler in Go

## Executive Summary

This document provides an in-depth technical explanation of the concurrent web crawler architecture, specifically designed to help C++ developers understand Go's approach to concurrency.

---

## Table of Contents

1. [Motivation & Goals](#motivation--goals)
2. [Concurrency Model Comparison](#concurrency-model-comparison)
3. [Architecture Decisions](#architecture-decisions)
4. [Data Flow Design](#data-flow-design)
5. [Synchronization Patterns](#synchronization-patterns)
6. [Error Handling Strategy](#error-handling-strategy)
7. [Performance Considerations](#performance-considerations)
8. [Lessons for C++ Developers](#lessons-for-c-developers)

---

## Motivation & Goals

### Primary Goals

1. **Demonstrate Go's concurrency primitives** - Show how goroutines, channels, and select statements create elegant concurrent code
2. **Handle thousands of concurrent tasks** - Without the memory overhead of OS threads
3. **Graceful shutdown** - Respond to signals and cancel all operations cleanly
4. **Rate limiting** - Be a good citizen of the web
5. **Progress tracking** - Real-time statistics and result storage

### Non-Goals

- Full-featured production crawler (no robots.txt, politeness policies, etc.)
- Distributed crawling across multiple machines
- JavaScript rendering (only static HTML)

---

## Concurrency Model Comparison

### C++ Threading Model

```
┌─────────────────────────────────────────────────────────────────────────┐
│                           C++ APPROACH                                   │
│                                                                          │
│  ┌──────────────────────────────────────────────────────────────────┐   │
│  │                        SHARED MEMORY                              │   │
│  │  ┌─────────────────────────────────────────────────────────────┐ │   │
│  │  │  std::queue<Job>  │  std::unordered_set<URL>  │  Stats      │ │   │
│  │  └─────────────────────────────────────────────────────────────┘ │   │
│  │                              ↑                                    │   │
│  │                    ┌─────────┴─────────┐                         │   │
│  │                    │  MUTEX PROTECTION  │                         │   │
│  │                    │  std::mutex        │                         │   │
│  │                    │  std::shared_mutex │                         │   │
│  │                    │  std::condition_var│                         │   │
│  │                    └─────────┬─────────┘                         │   │
│  └──────────────────────────────┼───────────────────────────────────┘   │
│                                 │                                        │
│         ┌───────────────────────┼───────────────────────┐               │
│         │                       │                       │               │
│         ▼                       ▼                       ▼               │
│   ┌──────────┐            ┌──────────┐            ┌──────────┐         │
│   │ Thread 1 │            │ Thread 2 │            │ Thread 3 │         │
│   │ ~1MB stk │            │ ~1MB stk │            │ ~1MB stk │         │
│   └──────────┘            └──────────┘            └──────────┘         │
│                                                                          │
│   ISSUES:                                                                │
│   • Lock contention under high concurrency                              │
│   • High memory overhead per thread                                      │
│   • Deadlock potential with multiple locks                              │
│   • Complex ownership/lifetime management                                │
└─────────────────────────────────────────────────────────────────────────┘
```

### Go Concurrency Model

```
┌─────────────────────────────────────────────────────────────────────────┐
│                            GO APPROACH                                   │
│                                                                          │
│   "Don't communicate by sharing memory; share memory by communicating"  │
│                                                                          │
│         ┌─────────┐   CHANNEL   ┌─────────┐   CHANNEL   ┌─────────┐    │
│         │  Main   │────────────►│ Workers │────────────►│ Results │    │
│         │Goroutin │   (jobs)    │  Pool   │  (results)  │Aggregatr│    │
│         └─────────┘             └─────────┘             └─────────┘    │
│                                                                          │
│   ┌──────────┐  ┌──────────┐  ┌──────────┐  ┌──────────┐               │
│   │Goroutin 1│  │Goroutin 2│  │Goroutin 3│  │   ...    │               │
│   │  ~2KB    │  │  ~2KB    │  │  ~2KB    │  │  ~2KB    │               │
│   └──────────┘  └──────────┘  └──────────┘  └──────────┘               │
│                                                                          │
│   ADVANTAGES:                                                            │
│   • No explicit locking for job distribution                            │
│   • Minimal memory per goroutine                                         │
│   • Channels provide synchronization                                     │
│   • Context provides unified cancellation                                │
└─────────────────────────────────────────────────────────────────────────┘
```

### Memory Comparison

| Resource | C++ (std::thread) | Go (goroutine) | Ratio |
|----------|-------------------|----------------|-------|
| Initial stack | 1-8 MB | 2 KB | 500-4000x |
| 1000 workers | 1-8 GB | 2 MB | 500-4000x |
| Context switch | OS scheduler | Go scheduler | ~10x faster |

---

## Architecture Decisions

### Decision 1: Worker Pool vs Goroutine-per-URL

**Rejected Alternative:** Spawn a goroutine for each URL
```go
// DON'T DO THIS
for _, url := range urls {
    go crawl(url)  // Unbounded goroutines!
}
```

**Chosen Approach:** Fixed worker pool
```go
// DO THIS
workers := make([]worker, numWorkers)
for i := range workers {
    go workers[i].run()  // Fixed number
}
```

**Rationale:**
- Prevents resource exhaustion with many URLs
- Easier to reason about resource usage
- Allows precise control over concurrency

### Decision 2: Semaphore for HTTP Request Limiting

Even with a fixed worker pool, we need to limit concurrent HTTP requests to avoid:
- Socket exhaustion
- Overwhelming target servers
- Memory pressure from buffered responses

**Implementation:** Buffered channel as counting semaphore

```go
// Capacity = max concurrent requests
semaphore := make(chan struct{}, 20)

// Acquire
semaphore <- struct{}{}

// Release
<-semaphore
```

**Why not just match worker count?**
Workers might be blocked on channel operations, but we want HTTP resources released. The semaphore provides a separate limit.

### Decision 3: sync.Map vs Mutex-Protected Map

**For URL Tracking:**

| Pattern | sync.Map | mutex + map |
|---------|----------|-------------|
| Write-once, read-many | ✅ Optimal | Good |
| Frequent updates | Okay | ✅ Better |
| Entry deletion | Possible | ✅ Better |
| Memory overhead | Higher per entry | Lower |

We chose `sync.Map` because:
1. URLs are written once (marked visited)
2. URLs are read many times (checking if visited)
3. No deletion needed during crawl

### Decision 4: Buffered vs Unbuffered Channels

| Channel | Type | Buffer Size | Rationale |
|---------|------|-------------|-----------|
| jobs | Buffered | N×2 | Decouple producer from workers |
| results | Buffered | N×2 | Prevent worker blocking |
| semaphore | Buffered | max_concurrent | Act as counting semaphore |
| done/signals | Buffered | 1 | Non-blocking signal send |

**Why buffer size = N×2?**
- Too small: Workers block frequently
- Too large: Wasted memory, delayed backpressure
- 2× workers is a reasonable balance

### Decision 5: Context for Cancellation

Go's `context.Context` is the idiomatic way to propagate cancellation. It's similar to C++20's stop_token but more established.

```
                    context.Background()
                           │
                           ▼
                  context.WithCancel()
                           │
                     ┌─────┴─────┐
                     │  cancel() │←── Signal handler
                     └─────┬─────┘
                           │
              ┌────────────┼────────────┐
              ▼            ▼            ▼
          Worker 1     Worker 2     Worker 3
              │            │            │
              ▼            ▼            ▼
          Fetcher 1    Fetcher 2    Fetcher 3
```

When `cancel()` is called, ALL goroutines receive the signal via `<-ctx.Done()`.

---

## Data Flow Design

### Phase 1: Job Submission

```
                    ┌───────────────────┐
                    │    Seed URLs      │
                    │  (from CLI/file)  │
                    └─────────┬─────────┘
                              │
                              ▼
                    ┌───────────────────┐
                    │   Jobs Channel    │
                    │    (buffered)     │
                    └─────────┬─────────┘
                              │
         ┌────────────────────┼────────────────────┐
         ▼                    ▼                    ▼
    ┌─────────┐          ┌─────────┐          ┌─────────┐
    │Worker 1 │          │Worker 2 │          │Worker N │
    └─────────┘          └─────────┘          └─────────┘
```

### Phase 2: Processing

```
    ┌─────────────────────────────────────────────────────────────┐
    │                         WORKER                               │
    │                                                              │
    │  1. Receive job from jobs channel                           │
    │  2. Check if URL already visited (sync.Map)                 │
    │  3. If visited: skip                                         │
    │  4. Mark as visited (atomic)                                 │
    │  5. Acquire semaphore (may block)                           │
    │  6. Get/create rate limiter for domain                      │
    │  7. Wait for rate limiter (may block)                       │
    │  8. Fetch URL (may block on I/O)                            │
    │  9. Parse HTML, extract links                                │
    │  10. Release semaphore                                       │
    │  11. Send result to results channel                         │
    │                                                              │
    └─────────────────────────────────────────────────────────────┘
```

### Phase 3: Aggregation

```
    ┌─────────────────────────────────────────────────────────────┐
    │                       AGGREGATOR                             │
    │                                                              │
    │  1. Receive result from results channel                     │
    │  2. Store result in slice (mutex protected)                 │
    │  3. Update statistics (atomic)                              │
    │  4. For each discovered link:                               │
    │     a. Check if depth < maxDepth                            │
    │     b. Check if domain is allowed                           │
    │     c. Submit as new job to jobs channel                    │
    │  5. Check if max URLs reached → cancel context              │
    │                                                              │
    └─────────────────────────────────────────────────────────────┘
```

---

## Synchronization Patterns

### Pattern 1: Select with Cancellation

Every blocking operation should check for cancellation:

```go
select {
case <-ctx.Done():
    return  // Cancelled
case job := <-jobs:
    process(job)
case result := <-results:
    aggregate(result)
case <-time.After(timeout):
    log.Println("Timeout")
}
```

### Pattern 2: WaitGroup for Completion

```go
var wg sync.WaitGroup

// Before starting each goroutine
wg.Add(1)
go func() {
    defer wg.Done()  // Guaranteed to run
    // work...
}()

// Wait for all to complete
wg.Wait()
```

### Pattern 3: Atomic Operations for Statistics

For simple counters, atomics avoid lock overhead:

```go
var counter atomic.Int64

// Increment (any goroutine)
counter.Add(1)

// Read (any goroutine)
value := counter.Load()
```

### Pattern 4: defer for Cleanup

Go's `defer` is like RAII but explicit:

```go
func process() error {
    semaphore <- struct{}{}  // Acquire
    defer func() { <-semaphore }()  // Release (guaranteed)
    
    file, err := os.Open("data.txt")
    if err != nil {
        return err  // Semaphore still released!
    }
    defer file.Close()  // File closed even on error
    
    // work...
    return nil
}
```

---

## Error Handling Strategy

### Go's Error Philosophy

Unlike C++ exceptions, Go uses explicit error returns:

```go
result, err := fetchURL(url)
if err != nil {
    // Handle error explicitly
    return fmt.Errorf("fetch failed: %w", err)
}
```

### Error Categories in This Crawler

| Category | Handling | Impact |
|----------|----------|--------|
| Network timeout | Log, mark failed | Continue crawling |
| Invalid URL | Skip | Continue |
| HTML parse error | Log, skip links | Continue |
| Rate limit error | Log, skip | Continue |
| Context cancelled | Stop worker | Graceful shutdown |
| Fatal error | Cancel all | Full shutdown |

### Error Aggregation

Errors are captured in `CrawlResult.Error` and counted in statistics, but don't stop the crawler:

```go
if result.Error != nil {
    atomic.AddInt64(&stats.URLsFailed, 1)
    log.Printf("Error: %v", result.Error)
} else {
    atomic.AddInt64(&stats.URLsProcessed, 1)
}
```

---

## Performance Considerations

### Bottleneck Analysis

| Bottleneck | Solution | Implementation |
|------------|----------|----------------|
| Network I/O | Concurrency | Worker pool + semaphore |
| DNS resolution | Go handles | Built into net/http |
| HTML parsing | CPU-bound | Parallelized by workers |
| Memory | Limit page size | io.LimitReader |
| Target server | Rate limiting | Per-domain limiters |

### Tuning Guidelines

1. **Workers**: Start with 10-20, increase until network saturated
2. **Max Concurrent**: Usually 2x workers
3. **Rate Limit**: 100ms-1s per domain depending on politeness
4. **Buffer Sizes**: 2x workers for channels

### Memory Management

Go has garbage collection, but we still manage memory:

```go
// Limit response body size
const maxBodySize = 10 * 1024 * 1024  // 10MB
body, _ := io.ReadAll(io.LimitReader(resp.Body, maxBodySize))
```

---

## Lessons for C++ Developers

### Mindset Shifts

1. **Don't fear goroutines**: They're cheap. Spawn them freely.
2. **Channels over mutexes**: Think about data flow, not data protection.
3. **Context everywhere**: Pass it to all blocking operations.
4. **Errors are values**: Handle them explicitly, don't catch exceptions.
5. **defer for cleanup**: Like RAII but explicit and flexible.

### Anti-Patterns to Avoid

```go
// ❌ Sharing memory, then synchronizing
var data []Result
var mu sync.Mutex

go func() {
    mu.Lock()
    data = append(data, result)
    mu.Unlock()
}()

// ✅ Communicating to share
results := make(chan Result)

go func() {
    results <- result
}()

// Receiver owns the data
for result := range results {
    data = append(data, result)
}
```

### When to Use What

| Use Case | C++ | Go |
|----------|-----|-----|
| Protect shared state | std::mutex | sync.Mutex (but prefer channels) |
| Thread-safe queue | mutex + condition_variable | Channel |
| Read-heavy map | std::shared_mutex | sync.RWMutex or sync.Map |
| Stop all threads | atomic flag | context.Context |
| Wait for completion | Joining threads | sync.WaitGroup |
| Resource cleanup | RAII | defer |

---

## Conclusion

This crawler demonstrates that Go's concurrency model enables simpler, more readable concurrent code without sacrificing performance. The key insight is that channels provide both synchronization AND communication, eliminating the need for explicit locks in most cases.

For a C++ developer, the main takeaway is: **think about data flow, not data protection**. Design your system around channels that move data between goroutines, rather than shared data structures protected by locks.

---

*Document Version: 1.0*
*Last Updated: 2024*
