package worker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/web-crawler/pkg/types"
)

// TestSemaphorePattern demonstrates the buffered channel as semaphore pattern
func TestSemaphorePattern(t *testing.T) {
	const maxConcurrent = 3
	const numWorkers = 10
	
	semaphore := make(chan struct{}, maxConcurrent)
	
	var wg sync.WaitGroup
	var maxActive atomic.Int32
	var currentActive atomic.Int32
	
	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			
			// Acquire semaphore
			semaphore <- struct{}{}
			defer func() { <-semaphore }()
			
			// Track active count
			active := currentActive.Add(1)
			
			// Update max if needed
			for {
				oldMax := maxActive.Load()
				if active <= oldMax {
					break
				}
				if maxActive.CompareAndSwap(oldMax, active) {
					break
				}
			}
			
			// Simulate work
			time.Sleep(10 * time.Millisecond)
			
			currentActive.Add(-1)
		}()
	}
	
	wg.Wait()
	
	if maxActive.Load() > maxConcurrent {
		t.Errorf("Max concurrent exceeded limit: got %d, want <= %d", maxActive.Load(), maxConcurrent)
	}
}

// TestContextCancellation tests that workers respond to context cancellation
func TestContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	
	jobsChan := make(chan types.CrawlJob, 10)
	
	var workerFinished atomic.Bool
	
	// Start a worker
	go func() {
		for {
			select {
			case <-ctx.Done():
				workerFinished.Store(true)
				return
			case <-jobsChan:
				// Process job
			}
		}
	}()
	
	// Give worker time to start
	time.Sleep(10 * time.Millisecond)
	
	// Cancel context
	cancel()
	
	// Wait for worker to finish
	time.Sleep(50 * time.Millisecond)
	
	if !workerFinished.Load() {
		t.Error("Worker should have finished after context cancellation")
	}
}

// TestSelectStatement demonstrates the select pattern
func TestSelectStatement(t *testing.T) {
	ch1 := make(chan string, 1)
	ch2 := make(chan string, 1)
	
	// Send to ch2
	ch2 <- "from channel 2"
	
	var received string
	
	// Select should pick ch2 since it has data
	select {
	case msg := <-ch1:
		received = msg
	case msg := <-ch2:
		received = msg
	default:
		received = "nothing"
	}
	
	if received != "from channel 2" {
		t.Errorf("Expected 'from channel 2', got '%s'", received)
	}
}

// TestWaitGroup demonstrates sync.WaitGroup usage
func TestWaitGroup(t *testing.T) {
	const numGoroutines = 5
	
	var wg sync.WaitGroup
	results := make(chan int, numGoroutines)
	
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			results <- id
		}(i)
	}
	
	// Wait in a goroutine, then close channel
	go func() {
		wg.Wait()
		close(results)
	}()
	
	// Collect all results
	collected := make([]int, 0, numGoroutines)
	for result := range results {
		collected = append(collected, result)
	}
	
	if len(collected) != numGoroutines {
		t.Errorf("Expected %d results, got %d", numGoroutines, len(collected))
	}
}

// TestChannelRange demonstrates ranging over a channel
func TestChannelRange(t *testing.T) {
	jobs := make(chan int, 3)
	
	// Send jobs
	jobs <- 1
	jobs <- 2
	jobs <- 3
	close(jobs) // Must close to stop range
	
	var sum int
	for job := range jobs {
		sum += job
	}
	
	if sum != 6 {
		t.Errorf("Expected sum 6, got %d", sum)
	}
}

// BenchmarkChannelSend benchmarks sending to a buffered channel
func BenchmarkChannelSend(b *testing.B) {
	ch := make(chan int, 1000)
	
	// Drain goroutine
	go func() {
		for range ch {
		}
	}()
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ch <- i
	}
	
	close(ch)
}
