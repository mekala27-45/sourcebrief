package claim

import (
	"testing"

	"github.com/mekala27-45/sourcebrief/internal/source"
)

func docWith(body string) source.Document {
	doc := source.Parse("a.md", "---\ntitle: Test\ndate: 2026-11-02\n---\n"+body+"\n")
	doc.ID = "S1"
	return doc
}

func TestSpanMatchesOriginalContent(t *testing.T) {
	doc := docWith("The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.")
	claims := Extract(doc)
	if len(claims) != 2 {
		t.Fatalf("got %d claims", len(claims))
	}
	for _, c := range claims {
		if doc.Content[c.Start:c.End] != c.Text {
			t.Errorf("span %d-%d = %q, claim text %q",
				c.Start, c.End, doc.Content[c.Start:c.End], c.Text)
		}
	}
	if claims[0].ID != "S1-C1" || claims[1].ID != "S1-C2" {
		t.Errorf("ids = %s, %s", claims[0].ID, claims[1].ID)
	}
}

func TestStructuredFields(t *testing.T) {
	cases := []struct {
		sentence  string
		subject   string
		attribute string
		value     string
	}{
		{"The Aurora X2 costs 1200 dollars.", "aurora x2", "price", "1200 dollars"},
		{"The price of the Aurora X2 is 1450 dollars.", "aurora x2", "price", "1450 dollars"},
		{"The Aurora X2 battery lasts 18 hours.", "aurora x2", "duration", "18 hours"},
		{"The battery life of the Aurora X2 is 14 hours.", "aurora x2", "duration", "14 hours"},
		{"Acme Robotics is headquartered in Austin.", "acme robotics", "headquarters", "austin"},
		{"The headquarters of Acme Robotics is Denver.", "acme robotics", "headquarters", "denver"},
		{"The TrailTank holds 40 liters.", "trailtank", "capacity", "40 liters"},
		{"The capacity of the TrailTank is 32 liters.", "trailtank", "capacity", "32 liters"},
		{"As of March 2026, the Aurora X2 costs 1200 dollars.", "aurora x2", "price", "1200 dollars"},
		{"The Aurora X2 is 1200 dollars.", "aurora x2", "price", "1200 dollars"},
	}
	for _, tc := range cases {
		claims := Extract(docWith(tc.sentence))
		if len(claims) != 1 {
			t.Fatalf("%q: %d claims", tc.sentence, len(claims))
		}
		c := claims[0]
		if c.Subject != tc.subject || c.Attribute != tc.attribute || c.Value != tc.value {
			t.Errorf("%q: got %q/%q/%q, want %q/%q/%q",
				tc.sentence, c.Subject, c.Attribute, c.Value,
				tc.subject, tc.attribute, tc.value)
		}
	}
}

func TestNegationParses(t *testing.T) {
	claims := Extract(docWith("The Aurora X2 does not support offline maps."))
	if len(claims) != 1 || !claims[0].Negated {
		t.Fatalf("claims = %+v", claims)
	}
	if claims[0].Attribute != "support" || claims[0].Value != "offline maps" {
		t.Errorf("attribute/value = %q/%q", claims[0].Attribute, claims[0].Value)
	}
	positive := Extract(docWith("The Aurora X2 supports offline maps."))
	if positive[0].Key() != claims[0].Key() {
		t.Error("positive and negated support claims must share a key")
	}
	other := Extract(docWith("The Aurora X2 supports voice control."))
	if other[0].Key() == claims[0].Key() {
		t.Error("different supported features must not share a key")
	}
}

func TestSentenceSplittingEdgeCases(t *testing.T) {
	doc := docWith("Dr. Lee measured 4.2 percent growth. The result held for a year! Did it repeat? Yes it did.")
	claims := Extract(doc)
	if len(claims) != 4 {
		t.Fatalf("got %d claims: %+v", len(claims), claims)
	}
	if claims[0].Text != "Dr. Lee measured 4.2 percent growth." {
		t.Errorf("first claim = %q", claims[0].Text)
	}
}

func TestHeadingsAndBullets(t *testing.T) {
	doc := docWith("# Heading line\n\n- The Aurora X2 costs 1200 dollars.\n- The Aurora X2 battery lasts 18 hours.")
	claims := Extract(doc)
	if len(claims) != 2 {
		t.Fatalf("got %d claims: %+v", len(claims), claims)
	}
	for _, c := range claims {
		if doc.Content[c.Start:c.End] != c.Text {
			t.Errorf("bullet span mismatch: %q against %q", doc.Content[c.Start:c.End], c.Text)
		}
	}
}

func TestNumbersIn(t *testing.T) {
	got := NumbersIn("costs 1,200 dollars, up 4.2 percent from 999")
	want := []float64{1200, 4.2, 999}
	if len(got) != len(want) {
		t.Fatalf("numbers = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("number %d = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestExtractAllDeterministic(t *testing.T) {
	var docs []source.Document
	for i, body := range []string{
		"The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours.",
		"The Aurora X2 costs 1450 dollars. The Aurora X2 screen is bright.",
		"Acme Robotics is headquartered in Austin. Acme Robotics employs 400 people.",
	} {
		doc := source.Parse(string(rune('a'+i))+".md", body+"\n")
		docs = append(docs, doc)
	}
	source.AssignIDs(docs)
	first := ExtractAll(docs)
	for run := 0; run < 25; run++ {
		again := ExtractAll(docs)
		if len(again) != len(first) {
			t.Fatal("claim count changed between runs")
		}
		for i := range first {
			if again[i].ID != first[i].ID || again[i].Start != first[i].Start {
				t.Fatalf("run %d claim %d changed: %s against %s", run, i, again[i].ID, first[i].ID)
			}
		}
	}
}

func TestTokensStemAndStopwords(t *testing.T) {
	got := Tokens("How much does the Aurora X2 cost and how long does it last?")
	for _, token := range got {
		if token == "how" || token == "does" || token == "the" {
			t.Errorf("stopword survived: %v", got)
		}
	}
	found := map[string]bool{}
	for _, token := range got {
		found[token] = true
	}
	if !found["cost"] || !found["last"] || !found["aurora"] {
		t.Errorf("tokens = %v", got)
	}
	if Stem("costs") != "cost" || Stem("lasts") != "last" || Stem("glass") != "glass" {
		t.Error("stemming mismatch")
	}
}
