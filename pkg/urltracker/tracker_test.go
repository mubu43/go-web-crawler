package urltracker

import (
	"sync"
	"testing"
)

// TestTryMark tests the basic functionality of TryMark
func TestTryMark(t *testing.T) {
	tracker := New()
	
	// First mark should succeed
	if !tracker.TryMark("https://example.com") {
		t.Error("First TryMark should return true")
	}
	
	// Second mark of same URL should fail
	if tracker.TryMark("https://example.com") {
		t.Error("Second TryMark of same URL should return false")
	}
	
	// Different URL should succeed
	if !tracker.TryMark("https://example.org") {
		t.Error("TryMark of different URL should return true")
	}
	
	// Count should be 2
	if tracker.Count() != 2 {
		t.Errorf("Expected count 2, got %d", tracker.Count())
	}
}

// TestIsVisited tests the IsVisited method
func TestIsVisited(t *testing.T) {
	tracker := New()
	
	// Should not be visited initially
	if tracker.IsVisited("https://example.com") {
		t.Error("URL should not be visited before marking")
	}
	
	// Mark the URL
	tracker.TryMark("https://example.com")
	
	// Now should be visited
	if !tracker.IsVisited("https://example.com") {
		t.Error("URL should be visited after marking")
	}
}

// TestGetAll tests the GetAll method
func TestGetAll(t *testing.T) {
	tracker := New()
	
	urls := []string{
		"https://example.com/1",
		"https://example.com/2",
		"https://example.com/3",
	}
	
	for _, url := range urls {
		tracker.TryMark(url)
	}
	
	all := tracker.GetAll()
	if len(all) != len(urls) {
		t.Errorf("Expected %d URLs, got %d", len(urls), len(all))
	}
	
	// Check all URLs are present
	urlSet := make(map[string]bool)
	for _, url := range all {
		urlSet[url] = true
	}
	
	for _, url := range urls {
		if !urlSet[url] {
			t.Errorf("URL %s not found in GetAll result", url)
		}
	}
}

// TestConcurrentTryMark tests thread-safety of TryMark
// This is a crucial test for a concurrent web crawler!
func TestConcurrentTryMark(t *testing.T) {
	tracker := New()
	
	const numGoroutines = 100
	const numURLsPerGoroutine = 100
	
	// All goroutines will try to mark the same set of URLs
	// Only one should succeed for each URL
	var wg sync.WaitGroup
	successCounts := make([]int64, numGoroutines)
	
	for i := 0; i < numGoroutines; i++ {
		wg.Add(1)
		go func(goroutineID int) {
			defer wg.Done()
			
			for j := 0; j < numURLsPerGoroutine; j++ {
				// All goroutines try to mark the same URLs
				url := "https://example.com/" + string(rune('0'+j%10))
				if tracker.TryMark(url) {
					successCounts[goroutineID]++
				}
			}
		}(i)
	}
	
	wg.Wait()
	
	// Count total successes
	var totalSuccesses int64
	for _, count := range successCounts {
		totalSuccesses += count
	}
	
	// We should have exactly 10 unique URLs marked (0-9)
	if tracker.Count() != 10 {
		t.Errorf("Expected 10 unique URLs, got %d", tracker.Count())
	}
	
	// Total successes should equal unique URLs
	if totalSuccesses != 10 {
		t.Errorf("Expected 10 successful marks, got %d", totalSuccesses)
	}
}

// BenchmarkTryMark benchmarks the TryMark operation
func BenchmarkTryMark(b *testing.B) {
	tracker := New()
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		url := "https://example.com/" + string(rune(i%1000))
		tracker.TryMark(url)
	}
}

// BenchmarkConcurrentTryMark benchmarks concurrent TryMark
func BenchmarkConcurrentTryMark(b *testing.B) {
	tracker := New()
	
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			url := "https://example.com/" + string(rune(i%1000))
			tracker.TryMark(url)
			i++
		}
	})
}

// TestMutexURLTracker tests the alternative mutex-based implementation
func TestMutexURLTracker(t *testing.T) {
	tracker := NewMutexTracker()
	
	// First mark should succeed
	if !tracker.TryMark("https://example.com") {
		t.Error("First TryMark should return true")
	}
	
	// Second mark of same URL should fail
	if tracker.TryMark("https://example.com") {
		t.Error("Second TryMark of same URL should return false")
	}
	
	// Count should be 1
	if tracker.Count() != 1 {
		t.Errorf("Expected count 1, got %d", tracker.Count())
	}
}
