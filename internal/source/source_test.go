package source

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseFrontMatter(t *testing.T) {
	content := "---\ntitle: Vendor sheet\ndate: 2026-11-02\nurl: https://example.com/spec\n---\nBody starts here.\n"
	doc := Parse("spec.md", content)
	if doc.Title != "Vendor sheet" {
		t.Errorf("title = %q", doc.Title)
	}
	if doc.DateText != "2026-11-02" || !doc.HasDate() {
		t.Errorf("date = %q", doc.DateText)
	}
	if doc.URL != "https://example.com/spec" {
		t.Errorf("url = %q", doc.URL)
	}
	if doc.Body != "Body starts here.\n" {
		t.Errorf("body = %q", doc.Body)
	}
	if content[doc.BodyOffset:] != doc.Body {
		t.Error("body offset does not point at the body")
	}
}

func TestParseWithoutFrontMatter(t *testing.T) {
	doc := Parse("notes.txt", "Plain text with no metadata.\n")
	if doc.Title != "notes" {
		t.Errorf("title fallback = %q", doc.Title)
	}
	if doc.HasDate() {
		t.Error("date should be unknown")
	}
	if doc.BodyOffset != 0 {
		t.Errorf("offset = %d", doc.BodyOffset)
	}
}

func TestParseUnclosedFrontMatterIsBody(t *testing.T) {
	content := "---\ntitle: Never closed\nSome text.\n"
	doc := Parse("x.md", content)
	if doc.Body != content {
		t.Error("unclosed front matter should stay in the body")
	}
}

func TestFreshnessClasses(t *testing.T) {
	reference := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		date string
		want string
	}{
		{"2026-12-01", "fresh"},
		{"2026-03-01", "aging"},
		{"2024-03-01", "stale"},
		{"2027-06-01", "future dated"},
		{"", "unknown date"},
	}
	for _, tc := range cases {
		content := "Body text here.\n"
		if tc.date != "" {
			content = "---\ndate: " + tc.date + "\n---\n" + content
		}
		doc := Parse("x.md", content)
		if got := doc.Freshness(reference, 365); got != tc.want {
			t.Errorf("date %q freshness = %q, want %q", tc.date, got, tc.want)
		}
	}
}

func TestLoadDirSortsAndSkipsQuestion(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"b-second.md":  "---\ntitle: Second\n---\nSecond body sentence here.\n",
		"a-first.md":   "---\ntitle: First\n---\nFirst body sentence here.\n",
		"question.txt": "What is the question?\n",
		"ignore.json":  "{}\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	docs, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("loaded %d docs, want 2", len(docs))
	}
	if docs[0].ID != "S1" || docs[0].Title != "First" {
		t.Errorf("first doc = %s %q", docs[0].ID, docs[0].Title)
	}
	if docs[1].ID != "S2" || docs[1].Title != "Second" {
		t.Errorf("second doc = %s %q", docs[1].ID, docs[1].Title)
	}
}

func TestLoadDirEmpty(t *testing.T) {
	if _, err := LoadDir(t.TempDir()); err == nil {
		t.Error("empty directory should error")
	}
	if _, err := LoadDir(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing directory should error")
	}
}

func TestAssignIDsDeterministicUnderShuffle(t *testing.T) {
	docs := []Document{
		{Path: "c.md", Title: "C"},
		{Path: "a.md", Title: "A"},
		{Path: "b.md", Title: "B"},
	}
	AssignIDs(docs)
	want := []string{"S1:a.md", "S2:b.md", "S3:c.md"}
	for i, doc := range docs {
		if got := doc.ID + ":" + doc.Path; got != want[i] {
			t.Errorf("doc %d = %s, want %s", i, got, want[i])
		}
	}
}
