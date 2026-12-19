package brief

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mekala27-45/sourcebrief/internal/claim"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

var reference = time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

func docs(bodies ...string) []source.Document {
	var out []source.Document
	for i, body := range bodies {
		content := "---\ntitle: Source " + string(rune('A'+i)) +
			"\ndate: 2026-11-02\n---\n" + body + "\n"
		out = append(out, source.Parse(string(rune('a'+i))+".md", content))
	}
	return out
}

func TestBriefSentencesAllCited(t *testing.T) {
	result := Build("How much does the Aurora X2 cost?", docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
		"The price of the Aurora X2 is 1450 dollars. The Aurora X2 ships in a box.",
	), Options{ReferenceDate: reference})
	if result.Refused {
		t.Fatalf("refused: %v", result.Warnings)
	}
	if len(result.Sentences) == 0 {
		t.Fatal("empty brief")
	}
	for _, sentence := range result.Sentences {
		if len(sentence.Citations) == 0 {
			t.Errorf("sentence without citation: %q", sentence.Text)
		}
	}
	if len(result.Contradictions) != 1 {
		t.Errorf("contradictions = %d", len(result.Contradictions))
	}
	joined := ""
	for _, sentence := range result.Sentences {
		joined += sentence.Text
	}
	if !strings.Contains(joined, "1200") || !strings.Contains(joined, "1450") {
		t.Errorf("both sides of the conflict should appear: %q", joined)
	}
}

func TestRefusalOnThinEvidence(t *testing.T) {
	one := Build("How much does the Aurora X2 cost?", docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
	), Options{ReferenceDate: reference})
	if !one.Refused || len(one.Sentences) != 0 {
		t.Errorf("single source should refuse by default: %+v", one)
	}
	allowed := Build("How much does the Aurora X2 cost?", docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
	), Options{ReferenceDate: reference, AllowSingleSource: true})
	if allowed.Refused {
		t.Errorf("allow single source should brief: %v", allowed.Warnings)
	}
	irrelevant := Build("How much does the Aurora X2 cost?", docs(
		"The soup simmers for 40 minutes. The bread rises on the counter.",
		"The tomatoes ripen in August. The herbs need morning sun.",
	), Options{ReferenceDate: reference})
	if !irrelevant.Refused {
		t.Error("irrelevant sources should refuse")
	}
}

func TestUnsupportedCandidateDropped(t *testing.T) {
	sources := docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
		"The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright.",
	)
	probe := Build("How much does the Aurora X2 cost?", sources, Options{ReferenceDate: reference})
	result := Build("How much does the Aurora X2 cost?", sources, Options{
		ReferenceDate: reference,
		ExtraCandidates: []Candidate{
			{Text: "The Aurora X2 costs 999 dollars.", ClaimIDs: []string{probe.Claims[0].ID}},
			{Text: "The Aurora X2 costs 1200 dollars.", ClaimIDs: []string{probe.Claims[0].ID}},
			{Text: "The Aurora X2 flies to the moon.", ClaimIDs: nil},
		},
	})
	if len(result.Dropped) != 2 {
		t.Errorf("dropped = %v, want the invented price and the uncited sentence", result.Dropped)
	}
	if result.Report.Dropped != 2 {
		t.Errorf("report dropped = %d", result.Report.Dropped)
	}
}

func TestVerifySentence(t *testing.T) {
	cited := []claim.Claim{{Text: "The Aurora X2 costs 1200 dollars."}}
	if !VerifySentence("The Aurora X2 costs 1200 dollars.", cited) {
		t.Error("exact claim should verify")
	}
	if VerifySentence("The Aurora X2 costs 999 dollars.", cited) {
		t.Error("wrong number should fail")
	}
	if VerifySentence("The Aurora X2 does not cost 1200 dollars.", cited) {
		t.Error("added negation should fail")
	}
	if VerifySentence("The Aurora X2 includes a free helicopter.", cited) {
		t.Error("invented feature should fail")
	}
	if VerifySentence("Anything at all.", nil) {
		t.Error("no citations should fail")
	}
}

func TestDeterministicUnderInputShuffle(t *testing.T) {
	sources := docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
		"The price of the Aurora X2 is 1450 dollars. The battery life of the Aurora X2 is 18 hours.",
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 14 hours.",
	)
	question := "How much does the Aurora X2 cost and how long does the battery last?"
	first := Build(question, sources, Options{ReferenceDate: reference})
	shuffled := []source.Document{sources[2], sources[0], sources[1]}
	for run := 0; run < 10; run++ {
		again := Build(question, shuffled, Options{ReferenceDate: reference})
		if len(again.Sentences) != len(first.Sentences) {
			t.Fatal("sentence count changed under shuffle")
		}
		for i := range first.Sentences {
			if again.Sentences[i].Text != first.Sentences[i].Text {
				t.Fatalf("sentence %d changed: %q against %q",
					i, again.Sentences[i].Text, first.Sentences[i].Text)
			}
		}
		if len(again.Contradictions) != len(first.Contradictions) {
			t.Fatal("contradiction count changed under shuffle")
		}
	}
}

func TestFreshnessFlagsAndStaleWarning(t *testing.T) {
	old := source.Parse("old.md", "---\ntitle: Old report\ndate: 2024-03-01\n---\nThe Aurora X2 costs 1200 dollars.\n")
	fresh := source.Parse("new.md", "---\ntitle: New sheet\ndate: 2026-12-01\n---\nThe Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.\n")
	result := Build("How much does the Aurora X2 cost?",
		[]source.Document{old, fresh}, Options{ReferenceDate: reference})
	if result.Report.StaleSources != 1 {
		t.Errorf("stale sources = %d", result.Report.StaleSources)
	}
	foundStale := false
	for _, flag := range result.Freshness {
		if flag.Status == "stale" {
			foundStale = true
			if flag.AgeDays == nil || *flag.AgeDays < 365 {
				t.Errorf("stale age = %v", flag.AgeDays)
			}
		}
	}
	if !foundStale {
		t.Error("no stale freshness flag")
	}
}

func TestNegatedClaimsDoNotMerge(t *testing.T) {
	result := Build("Does the Aurora X2 support offline maps?", docs(
		"The Aurora X2 supports offline maps. The Aurora X2 battery lasts 18 hours.",
		"The Aurora X2 does not support offline maps. The Aurora X2 screen is bright.",
	), Options{ReferenceDate: reference})
	joined := ""
	for _, sentence := range result.Sentences {
		joined += sentence.Text + "\n"
		if strings.Contains(sentence.Text, "supports offline") {
			for _, citation := range sentence.Citations {
				if strings.Contains(citation.Quote, "does not") {
					t.Error("negated claim merged into positive sentence")
				}
			}
		}
	}
	if !strings.Contains(joined, "does not support") {
		t.Errorf("negated side missing from brief: %q", joined)
	}
}

func TestResultJSONShape(t *testing.T) {
	result := Build("How much does the Aurora X2 cost?", docs(
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
		"The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright.",
	), Options{ReferenceDate: reference})
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"question", "sentences", "contradictions", "freshness", "report"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("JSON missing %q", key)
		}
	}
}
