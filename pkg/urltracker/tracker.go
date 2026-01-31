// Package urltracker provides thread-safe URL tracking to prevent duplicate crawls.
//
// # Concurrency Design Decision
//
// This is one of the most critical components from a concurrency perspective.
// Multiple worker goroutines will simultaneously try to:
//   - Check if a URL has been visited
//   - Mark a URL as visited
//
// We offer two implementations to demonstrate different approaches:
//
// 1. sync.Map: Go's built-in concurrent map, optimized for cases where keys are
//    only written once but read many times. Perfect for URL tracking!
//
// 2. Mutex + map: Traditional approach, similar to what you'd do in C++ with
//    std::mutex + std::unordered_set. Included for comparison.
//
// The sync.Map version is preferred because:
//   - No explicit locking needed
//   - Optimized for our access pattern (write-once, read-many)
//   - Better performance under high contention
package urltracker

import (
	"sync"
	"sync/atomic"
)

// URLTracker provides thread-safe tracking of visited URLs.
// Think of this as equivalent to a C++ class with a std::unordered_set<std::string>
// protected by a std::shared_mutex, but using Go's sync.Map instead.
type URLTracker struct {
	// sync.Map is a specialized concurrent map that performs well when:
	// - Keys are only written once (like our visited URLs)
	// - The map is read much more often than it's written
	// Unlike a regular map + mutex, sync.Map handles its own synchronization.
	visited sync.Map
	
	// Atomic counter for the number of tracked URLs
	// atomic.Int64 is Go's equivalent to std::atomic<int64_t>
	count atomic.Int64
}

// New creates a new URLTracker.
func New() *URLTracker {
	return &URLTracker{}
}

// TryMark attempts to mark a URL as visited.
// Returns true if this is the first time we've seen this URL (and it's now marked).
// Returns false if the URL was already visited.
//
// This is an atomic "check-and-set" operation - crucial for avoiding race conditions.
// In C++, you might implement this with a mutex lock around both the check and insert.
// With sync.Map, the LoadOrStore method does this atomically.
func (t *URLTracker) TryMark(url string) bool {
	// LoadOrStore atomically:
	// 1. Checks if the key exists
	// 2. If not, stores the value and returns (storedValue, false)
	// 3. If yes, returns (existingValue, true)
	//
	// The 'loaded' return value tells us if the key already existed.
	_, loaded := t.visited.LoadOrStore(url, struct{}{})
	
	if !loaded {
		// This was a new URL, increment our counter
		t.count.Add(1)
		return true // URL was newly marked
	}
	return false // URL was already visited
}

// IsVisited checks if a URL has been visited without marking it.
func (t *URLTracker) IsVisited(url string) bool {
	_, exists := t.visited.Load(url)
	return exists
}

// Count returns the number of tracked URLs.
func (t *URLTracker) Count() int64 {
	return t.count.Load()
}

// GetAll returns all visited URLs. Useful for saving progress.
// Note: This creates a snapshot; the map may change during iteration.
func (t *URLTracker) GetAll() []string {
	var urls []string
	t.visited.Range(func(key, value interface{}) bool {
		urls = append(urls, key.(string))
		return true // continue iteration
	})
	return urls
}

// -----------------------------------------------------------------------------
// Alternative Implementation: Mutex + Map
// Included for educational comparison with C++ patterns
// -----------------------------------------------------------------------------

// MutexURLTracker is an alternative implementation using traditional mutex locking.
// This is more similar to what you'd write in C++ with std::mutex.
type MutexURLTracker struct {
	mu      sync.RWMutex          // RWMutex allows multiple readers OR one writer
	visited map[string]struct{}   // Using struct{} as value (zero bytes)
	count   int64
}

// NewMutexTracker creates a new mutex-based tracker.
func NewMutexTracker() *MutexURLTracker {
	return &MutexURLTracker{
		visited: make(map[string]struct{}),
	}
}

// TryMark attempts to mark a URL (mutex version).
// Uses a full write lock because we might modify the map.
func (t *MutexURLTracker) TryMark(url string) bool {
	t.mu.Lock()
	defer t.mu.Unlock() // Go's defer is like RAII - guaranteed to run on function exit
	
	if _, exists := t.visited[url]; exists {
		return false
	}
	
	t.visited[url] = struct{}{}
	t.count++
	return true
}

// IsVisited checks if a URL has been visited (mutex version).
// Uses a read lock since we're not modifying the map.
func (t *MutexURLTracker) IsVisited(url string) bool {
	t.mu.RLock()
	defer t.mu.RUnlock()
	
	_, exists := t.visited[url]
	return exists
}

// Count returns the number of tracked URLs.
func (t *MutexURLTracker) Count() int64 {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.count
}
