// Package source loads local source documents and their metadata.
//
// A source is a plain text or Markdown file. Metadata lives in a small
// front matter block at the top of the file:
//
//	---
//	title: Vendor specification sheet
//	date: 2026-11-02
//	url: https://example.com/spec
//	---
//	Body text starts here.
//
// Files without front matter still load. The title falls back to the file
// name and the date is reported as unknown. Nothing in this package touches
// the network. A url in the metadata is carried through as a citation label
// only and is never fetched.
package source

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Document is one loaded source with its metadata and full original text.
// Content holds the file exactly as read so claim spans can point into it.
type Document struct {
	ID         string    `json:"id"`
	Title      string    `json:"title"`
	Date       time.Time `json:"-"`
	DateText   string    `json:"date,omitempty"`
	URL        string    `json:"url,omitempty"`
	Path       string    `json:"path,omitempty"`
	Content    string    `json:"-"`
	Body       string    `json:"-"`
	BodyOffset int       `json:"-"`
}

// HasDate reports whether the source carried a parseable date.
func (d Document) HasDate() bool { return !d.Date.IsZero() }

// AgeDays returns the age of the source in whole days at the reference
// date. The second result is false when the source has no date.
func (d Document) AgeDays(reference time.Time) (int, bool) {
	if !d.HasDate() {
		return 0, false
	}
	return int(reference.Sub(d.Date).Hours() / 24), true
}

// Freshness classifies a source against a reference date. staleDays is the
// age past which a source counts as stale. Half of that age counts as aging.
func (d Document) Freshness(reference time.Time, staleDays int) string {
	age, ok := d.AgeDays(reference)
	if !ok {
		return "unknown date"
	}
	switch {
	case age < 0:
		return "future dated"
	case staleDays > 0 && age > staleDays:
		return "stale"
	case staleDays > 0 && age > staleDays/2:
		return "aging"
	default:
		return "fresh"
	}
}

// Parse builds a Document from raw file content. name is used for the path
// label and as a fallback title. The ID is left empty here; loaders assign
// IDs after sorting so IDs stay deterministic.
func Parse(name, content string) Document {
	doc := Document{Path: name, Content: content, Body: content}
	body, offset, meta := splitFrontMatter(content)
	doc.Body = body
	doc.BodyOffset = offset
	doc.Title = strings.TrimSpace(meta["title"])
	doc.URL = strings.TrimSpace(meta["url"])
	if doc.URL == "" {
		doc.URL = strings.TrimSpace(meta["source"])
	}
	if raw := strings.TrimSpace(meta["date"]); raw != "" {
		if parsed, err := time.Parse("2006-01-02", raw); err == nil {
			doc.Date = parsed
			doc.DateText = raw
		}
	}
	if doc.Title == "" {
		base := filepath.Base(name)
		doc.Title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	return doc
}

// splitFrontMatter returns the body, the byte offset where the body starts
// in the original content, and the metadata pairs. Content without a front
// matter block comes back unchanged with offset zero.
func splitFrontMatter(content string) (string, int, map[string]string) {
	meta := map[string]string{}
	trimmed := strings.TrimLeft(content, " \t\r\n")
	lead := len(content) - len(trimmed)
	if !strings.HasPrefix(trimmed, "---") {
		return content, 0, meta
	}
	rest := trimmed[3:]
	// The opening fence must end its line.
	if rest != "" && rest[0] != '\n' && rest[0] != '\r' {
		return content, 0, meta
	}
	lines := strings.SplitAfter(rest, "\n")
	consumed := lead + 3
	for _, line := range lines {
		consumed += len(line)
		text := strings.TrimSpace(line)
		if text == "---" {
			return content[consumed:], consumed, meta
		}
		if key, value, ok := strings.Cut(text, ":"); ok {
			meta[strings.ToLower(strings.TrimSpace(key))] = strings.TrimSpace(value)
		}
	}
	// No closing fence. Treat the whole file as body rather than guessing.
	return content, 0, map[string]string{}
}

// LoadDir reads every .md and .txt file in dir. Files are read by a small
// worker pool, then sorted by file name before IDs are assigned, so the
// result order never depends on which read finished first.
func LoadDir(dir string) ([]Document, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read sources directory: %w", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(entry.Name(), "question.txt") {
			continue // convention: the research question, not a source
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext == ".md" || ext == ".txt" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return nil, fmt.Errorf("no .md or .txt sources found in %s", dir)
	}

	type result struct {
		index int
		doc   Document
		err   error
	}
	results := make([]result, len(names))
	jobs := make(chan int)
	var wg sync.WaitGroup
	workers := 8
	if len(names) < workers {
		workers = len(names)
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				path := filepath.Join(dir, names[index])
				data, err := os.ReadFile(path)
				if err != nil {
					results[index] = result{index: index, err: fmt.Errorf("read %s: %w", path, err)}
					continue
				}
				results[index] = result{index: index, doc: Parse(path, string(data))}
			}
		}()
	}
	for i := range names {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	docs := make([]Document, 0, len(names))
	for _, r := range results {
		if r.err != nil {
			return nil, r.err
		}
		docs = append(docs, r.doc)
	}
	AssignIDs(docs)
	return docs, nil
}

// AssignIDs sorts documents by path, then title, and stamps S1, S2, and so
// on. Sorting here is what makes every later stage deterministic even when
// documents arrive in completion order from concurrent work.
func AssignIDs(docs []Document) {
	sort.SliceStable(docs, func(i, j int) bool {
		if docs[i].Path != docs[j].Path {
			return docs[i].Path < docs[j].Path
		}
		return docs[i].Title < docs[j].Title
	})
	for i := range docs {
		docs[i].ID = fmt.Sprintf("S%d", i+1)
	}
}
