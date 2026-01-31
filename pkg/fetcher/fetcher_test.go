package fetcher

import (
	"net/url"
	"testing"
)

// TestResolveURL tests URL resolution from relative to absolute
func TestResolveURL(t *testing.T) {
	f := &Fetcher{}
	
	base, _ := url.Parse("https://example.com/page/")
	
	tests := []struct {
		name     string
		href     string
		expected string
	}{
		{"Absolute URL", "https://other.com/path", "https://other.com/path"},
		{"Relative path", "other", "https://example.com/page/other"},
		{"Relative from root", "/root/path", "https://example.com/root/path"},
		{"Fragment only", "#section", ""},
		{"JavaScript", "javascript:void(0)", ""},
		{"Mailto", "mailto:test@example.com", ""},
		{"Empty", "", ""},
		{"With fragment", "/path#section", "https://example.com/path"},
		{"Protocol relative", "//other.com/path", "https://other.com/path"},
	}
	
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := f.resolveURL(base, tt.href)
			if result != tt.expected {
				t.Errorf("resolveURL(%q) = %q, want %q", tt.href, result, tt.expected)
			}
		})
	}
}

// TestParseHTML tests HTML parsing for title and links
func TestParseHTML(t *testing.T) {
	f := &Fetcher{}
	
	html := `
<!DOCTYPE html>
<html>
<head>
    <title>Test Page</title>
</head>
<body>
    <a href="/page1">Link 1</a>
    <a href="https://example.com/page2">Link 2</a>
    <a href="javascript:void(0)">JS Link</a>
    <a href="#anchor">Anchor</a>
</body>
</html>
`
	
	title, links, err := f.ParseHTML("https://example.com/", []byte(html))
	
	if err != nil {
		t.Fatalf("ParseHTML returned error: %v", err)
	}
	
	if title != "Test Page" {
		t.Errorf("Expected title 'Test Page', got %q", title)
	}
	
	// Should have 2 valid links (JS and anchor are filtered)
	if len(links) != 2 {
		t.Errorf("Expected 2 links, got %d: %v", len(links), links)
	}
	
	expectedLinks := map[string]bool{
		"https://example.com/page1": true,
		"https://example.com/page2": true,
	}
	
	for _, link := range links {
		if !expectedLinks[link] {
			t.Errorf("Unexpected link: %s", link)
		}
	}
}

// TestParseHTMLDeduplication tests that duplicate links are removed
func TestParseHTMLDeduplication(t *testing.T) {
	f := &Fetcher{}
	
	html := `
<html>
<body>
    <a href="/page1">Link 1</a>
    <a href="/page1">Link 1 again</a>
    <a href="/page1">Link 1 third time</a>
</body>
</html>
`
	
	_, links, err := f.ParseHTML("https://example.com/", []byte(html))
	
	if err != nil {
		t.Fatalf("ParseHTML returned error: %v", err)
	}
	
	// Should have only 1 unique link
	if len(links) != 1 {
		t.Errorf("Expected 1 unique link, got %d: %v", len(links), links)
	}
}

// TestParseHTMLMalformed tests handling of malformed HTML
func TestParseHTMLMalformed(t *testing.T) {
	f := &Fetcher{}
	
	// Malformed but parseable HTML
	html := `<html><body>
<a href="/page1">Not closed properly
<a href="/page2">Another link</a>
</body></html>`
	
	_, links, err := f.ParseHTML("https://example.com/", []byte(html))
	
	if err != nil {
		t.Fatalf("ParseHTML should handle malformed HTML: %v", err)
	}
	
	if len(links) != 2 {
		t.Errorf("Expected 2 links from malformed HTML, got %d", len(links))
	}
}

// BenchmarkParseHTML benchmarks HTML parsing
func BenchmarkParseHTML(b *testing.B) {
	f := &Fetcher{}
	
	html := []byte(`
<!DOCTYPE html>
<html>
<head><title>Benchmark Page</title></head>
<body>
<a href="/link1">1</a><a href="/link2">2</a><a href="/link3">3</a>
<a href="/link4">4</a><a href="/link5">5</a><a href="/link6">6</a>
<a href="/link7">7</a><a href="/link8">8</a><a href="/link9">9</a>
<a href="/link10">10</a>
</body>
</html>
`)
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f.ParseHTML("https://example.com/", html)
	}
}
