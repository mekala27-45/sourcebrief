package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDemoRuns(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"demo"}, &out, &errOut); code != 0 {
		t.Fatalf("demo exit %d: %s", code, errOut.String())
	}
	text := out.String()
	for _, want := range []string{"Brief", "Contradictions", "Freshness", "Run report", "[S1]"} {
		if !strings.Contains(text, want) {
			t.Errorf("demo output missing %q", want)
		}
	}
}

func TestDemoJSON(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"demo", "--json"}, &out, &errOut); code != 0 {
		t.Fatalf("demo json exit %d: %s", code, errOut.String())
	}
	var decoded map[string]any
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("demo JSON does not parse: %v", err)
	}
	if decoded["refused"] != false {
		t.Errorf("demo refused = %v", decoded["refused"])
	}
}

func TestEvalCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"eval"}, &out, &errOut); code != 0 {
		t.Fatalf("eval exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "All gates passed.") {
		t.Errorf("eval output: %s", out.String())
	}
}

func TestBriefCommand(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.md":         "---\ntitle: Vendor\ndate: 2026-11-02\n---\nThe Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.\n",
		"b.md":         "---\ntitle: Review\ndate: 2026-10-15\n---\nThe Aurora X2 costs 1450 dollars. The Aurora X2 screen is bright.\n",
		"question.txt": "How much does the Aurora X2 cost?\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	code := run([]string{"brief", "--question", "How much does the Aurora X2 cost?",
		"--sources", dir, "--as-of", "2026-12-19", "--json"}, &out, &errOut)
	if code != 0 {
		t.Fatalf("brief exit %d: %s", code, errOut.String())
	}
	var decoded struct {
		Refused   bool `json:"refused"`
		Sentences []struct {
			Text      string `json:"text"`
			Citations []any  `json:"citations"`
		} `json:"sentences"`
		Contradictions []any `json:"contradictions"`
	}
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Refused || len(decoded.Sentences) == 0 {
		t.Errorf("brief result: %+v", decoded)
	}
	if len(decoded.Contradictions) != 1 {
		t.Errorf("contradictions = %d", len(decoded.Contradictions))
	}
}

func TestUsageErrors(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run(nil, &out, &errOut); code != 2 {
		t.Errorf("no args exit = %d", code)
	}
	if code := run([]string{"brief"}, &out, &errOut); code != 2 {
		t.Errorf("brief without flags exit = %d", code)
	}
	if code := run([]string{"nonsense"}, &out, &errOut); code != 2 {
		t.Errorf("unknown command exit = %d", code)
	}
	if code := run([]string{"help"}, &out, &errOut); code != 0 {
		t.Errorf("help exit = %d", code)
	}
}
