// Package eval runs a labeled case set through the brief pipeline and
// scores the parts that matter: whether citations support their sentences,
// whether planted contradictions get flagged, whether thin evidence is
// refused, and whether unsupported candidate sentences get dropped.
//
// Cases are small source sets written for this evaluation. Ground truth is
// stated per case: how many contradictions were planted, whether the brief
// should refuse, and which claim text must appear. The checker in this
// package re-derives support from the raw source text instead of trusting
// the brief builder, so a builder bug cannot grade itself.
package eval

import (
	"fmt"
	"strings"
	"time"

	"github.com/mekala27-45/sourcebrief/internal/brief"
	"github.com/mekala27-45/sourcebrief/internal/claim"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

// Case is one labeled scenario.
type Case struct {
	Name            string
	Question        string
	Sources         []source.Document
	Contradictions  int      // planted cross source conflicts
	Refuse          bool     // brief should refuse
	MustInclude     []string // substrings expected in brief sentences
	UnsupportedText string   // candidate sentence that must be dropped
}

// Metrics is the scored outcome over all cases.
type Metrics struct {
	Cases               int      `json:"cases"`
	CitationPrecision   float64  `json:"citation_precision"`
	CitationsChecked    int      `json:"citations_checked"`
	SpanAccuracy        float64  `json:"span_accuracy"`
	ContradictionRecall float64  `json:"contradiction_recall"`
	ContradictionsFound int      `json:"contradictions_found"`
	ContradictionsTotal int      `json:"contradictions_planted"`
	RefusalAccuracy     float64  `json:"refusal_accuracy"`
	InclusionRecall     float64  `json:"inclusion_recall"`
	UnsupportedDropped  float64  `json:"unsupported_dropped"`
	Failures            []string `json:"failures,omitempty"`
}

// Gates are the minimum scores a run must hold. They were set from the
// first measured run with a small margin, not picked to look good.
var Gates = struct {
	CitationPrecision   float64
	SpanAccuracy        float64
	ContradictionRecall float64
	RefusalAccuracy     float64
	InclusionRecall     float64
	UnsupportedDropped  float64
}{
	CitationPrecision:   0.95,
	SpanAccuracy:        1.00,
	ContradictionRecall: 0.90,
	RefusalAccuracy:     0.90,
	InclusionRecall:     0.85,
	UnsupportedDropped:  1.00,
}

// Passed reports whether every gate holds, with one line per failed gate.
func (m Metrics) Passed() (bool, []string) {
	var failed []string
	check := func(name string, got, gate float64) {
		if got < gate {
			failed = append(failed, fmt.Sprintf("%s %.3f below gate %.3f", name, got, gate))
		}
	}
	check("citation precision", m.CitationPrecision, Gates.CitationPrecision)
	check("span accuracy", m.SpanAccuracy, Gates.SpanAccuracy)
	check("contradiction recall", m.ContradictionRecall, Gates.ContradictionRecall)
	check("refusal accuracy", m.RefusalAccuracy, Gates.RefusalAccuracy)
	check("inclusion recall", m.InclusionRecall, Gates.InclusionRecall)
	check("unsupported dropped", m.UnsupportedDropped, Gates.UnsupportedDropped)
	return len(failed) == 0, failed
}

func doc(name, title, date, body string) source.Document {
	content := "---\ntitle: " + title + "\ndate: " + date + "\n---\n" + body + "\n"
	return source.Parse(name, content)
}

var reference = time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)

// Cases returns the labeled set. Dates sit around the reference date so
// freshness varies, but freshness itself is covered by unit tests.
func Cases() []Case {
	return []Case{
		{
			Name:     "price conflict across wording",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours."),
				doc("b.md", "Retailer listing", "2026-12-01", "The price of the Aurora X2 is 1450 dollars. The Aurora X2 ships in a recycled box."),
			},
			Contradictions: 1,
			MustInclude:    []string{"1200 dollars", "1450 dollars"},
		},
		{
			Name:     "agreeing price, different format",
			Question: "How much does the Aurora X2 cost per month?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 plan costs 120 dollars per month. The Aurora X2 plan includes support."),
				doc("b.md", "Review", "2026-10-15", "The Aurora X2 plan costs $120 monthly. The Aurora X2 plan supports two devices."),
			},
			Contradictions: 0,
			MustInclude:    []string{"120"},
		},
		{
			Name:     "duration conflict",
			Question: "How long does the Aurora X2 battery last?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 battery lasts 18 hours. The Aurora X2 battery charges over USB."),
				doc("b.md", "Field test", "2026-09-20", "The battery life of the Aurora X2 is 14 hours. The Aurora X2 battery survived a drop test."),
			},
			Contradictions: 1,
			MustInclude:    []string{"18 hours", "14 hours"},
		},
		{
			Name:     "headquarters conflict",
			Question: "Where is Acme Robotics headquartered?",
			Sources: []source.Document{
				doc("a.md", "Company profile", "2026-08-01", "Acme Robotics is headquartered in Austin. Acme Robotics employs 400 people."),
				doc("b.md", "Directory entry", "2025-05-01", "The headquarters of Acme Robotics is Denver. Acme Robotics builds warehouse robots."),
			},
			Contradictions: 1,
			MustInclude:    []string{"Austin", "Denver"},
		},
		{
			Name:     "negation conflict",
			Question: "Does the Aurora X2 support offline maps?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 supports offline maps. The Aurora X2 supports voice control."),
				doc("b.md", "Review", "2026-10-15", "The Aurora X2 does not support offline maps. The Aurora X2 screen is bright."),
			},
			Contradictions: 1,
			MustInclude:    []string{"offline maps"},
		},
		{
			Name:     "capacity conflict",
			Question: "How much water does the TrailTank hold?",
			Sources: []source.Document{
				doc("a.md", "Spec sheet", "2026-11-10", "The TrailTank holds 40 liters. The TrailTank weighs 6 kilograms."),
				doc("b.md", "Retailer", "2026-11-25", "The capacity of the TrailTank is 32 liters. The TrailTank fits a truck bed."),
			},
			Contradictions: 1,
			MustInclude:    []string{"40 liters", "32 liters"},
		},
		{
			Name:     "release month conflict, same year",
			Question: "When is the release date of the Aurora X3?",
			Sources: []source.Document{
				doc("a.md", "Vendor note", "2026-11-02", "The release date of the Aurora X3 is March 2027. The Aurora X3 uses a brighter screen."),
				doc("b.md", "Trade press", "2026-12-05", "The release date of the Aurora X3 is April 2027. The Aurora X3 adds a second camera."),
			},
			Contradictions: 1,
			MustInclude:    []string{"March 2027", "April 2027"},
		},
		{
			Name:     "percent conflict",
			Question: "What rate does the Harbor fund report?",
			Sources: []source.Document{
				doc("a.md", "Fund report", "2026-11-15", "The Harbor fund reports a rate of 4.2 percent. The Harbor fund holds municipal bonds."),
				doc("b.md", "Summary", "2026-12-02", "The Harbor fund reports a rate of 5.1 percent. The Harbor fund charges a small fee."),
			},
			Contradictions: 1,
		},
		{
			Name:     "two conflicts in one set",
			Question: "What does the Aurora X2 cost and how long does the battery last?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours."),
				doc("b.md", "Retailer", "2026-12-01", "The Aurora X2 costs 1450 dollars. The Aurora X2 battery lasts 14 hours."),
				doc("c.md", "Review", "2026-10-15", "The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright outdoors."),
			},
			Contradictions: 2,
			MustInclude:    []string{"1200 dollars", "1450 dollars"},
		},
		{
			Name:     "agreeing sources merge citations",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours."),
				doc("b.md", "Review", "2026-10-15", "The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright."),
			},
			Contradictions: 0,
			MustInclude:    []string{"1200 dollars"},
		},
		{
			Name:     "extra detail is not a conflict",
			Question: "How many ports does the DockPro support?",
			Sources: []source.Document{
				doc("a.md", "Spec sheet", "2026-11-10", "The DockPro supports 2 ports. The DockPro weighs 1 kilograms."),
				doc("b.md", "Review", "2026-11-20", "The DockPro supports 2 USB ports and 1 HDMI port. The DockPro case is aluminum."),
			},
			Contradictions: 0,
			MustInclude:    []string{"ports"},
		},
		{
			Name:     "rounded numbers agree",
			Question: "How many people does Acme Robotics employ?",
			Sources: []source.Document{
				doc("a.md", "Profile", "2026-08-01", "Acme Robotics employs 400 people. Acme Robotics is headquartered in Austin."),
				doc("b.md", "Directory", "2026-09-01", "Acme Robotics employs 403 people. Acme Robotics builds warehouse robots."),
			},
			Contradictions: 0,
		},
		{
			Name:     "thin evidence, one source",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours."),
			},
			Refuse: true,
		},
		{
			Name:     "irrelevant sources",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Cooking notes", "2026-11-02", "The soup simmers for 40 minutes. The bread rises on the counter."),
				doc("b.md", "Garden notes", "2026-11-03", "The tomatoes ripen in August. The herbs need morning sun."),
			},
			Refuse: true,
		},
		{
			Name:     "one relevant claim only",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars."),
				doc("b.md", "Garden notes", "2026-11-03", "The tomatoes ripen in August. The herbs need morning sun."),
			},
			Refuse: true,
		},
		{
			Name:     "unsupported candidate dropped",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours."),
				doc("b.md", "Review", "2026-10-15", "The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright."),
			},
			MustInclude:     []string{"1200 dollars"},
			UnsupportedText: "The Aurora X2 costs 999 dollars and includes a free helicopter.",
		},
		{
			Name:     "invented feature candidate dropped",
			Question: "How long does the Aurora X2 battery last?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 battery lasts 18 hours. The Aurora X2 battery charges over USB."),
				doc("b.md", "Field test", "2026-09-20", "The Aurora X2 battery lasts 18 hours. The Aurora X2 battery survived a drop test."),
			},
			MustInclude:     []string{"18 hours"},
			UnsupportedText: "The Aurora X2 battery lasts 18 hours and powers a small house for a week.",
		},
		{
			Name:     "weight conflict",
			Question: "How much does the TrailTank weigh in kilograms?",
			Sources: []source.Document{
				doc("a.md", "Spec sheet", "2026-11-10", "The TrailTank weighs 6 kilograms. The TrailTank holds 40 liters."),
				doc("b.md", "Retailer", "2026-11-25", "The weight of the TrailTank is 8 kilograms. The TrailTank fits a truck bed."),
			},
			Contradictions: 1,
			MustInclude:    []string{"6 kilograms", "8 kilograms"},
		},
		{
			Name:     "population conflict",
			Question: "What is the population of Riverton?",
			Sources: []source.Document{
				doc("a.md", "Census summary", "2026-06-01", "The population of Riverton is 52000 people. Riverton sits on a river bend."),
				doc("b.md", "City profile", "2024-06-01", "The population of Riverton is 47500 people. Riverton hosts a summer fair."),
			},
			Contradictions: 1,
			MustInclude:    []string{"52000", "47500"},
		},
		{
			Name:     "version conflict",
			Question: "What version is the Harbor toolkit at?",
			Sources: []source.Document{
				doc("a.md", "Release note", "2026-12-01", "The version of the Harbor toolkit is 3. The Harbor toolkit reads local files."),
				doc("b.md", "Docs snapshot", "2026-08-01", "The version of the Harbor toolkit is 2. The Harbor toolkit writes reports."),
			},
			Contradictions: 1,
		},
		{
			Name:     "same source disagreement ignored",
			Question: "How much does the Aurora X2 cost?",
			Sources: []source.Document{
				doc("a.md", "Vendor sheet", "2026-11-02", "The Aurora X2 costs 1200 dollars. The Aurora X2 battery lasts 18 hours. The Aurora X2 battery lasts 14 hours in cold weather."),
				doc("b.md", "Review", "2026-10-15", "The Aurora X2 costs 1200 dollars. The Aurora X2 screen is bright."),
			},
			Contradictions: 0,
			MustInclude:    []string{"1200 dollars"},
		},
		{
			Name:     "stale source still briefed with flag",
			Question: "Where is Acme Robotics headquartered?",
			Sources: []source.Document{
				doc("a.md", "Company profile", "2026-08-01", "Acme Robotics is headquartered in Austin. Acme Robotics employs 400 people."),
				doc("b.md", "Old directory", "2023-01-15", "Acme Robotics is headquartered in Austin. Acme Robotics builds warehouse robots."),
			},
			Contradictions: 0,
			MustInclude:    []string{"Austin"},
		},
	}
}

// Run scores every case and returns aggregate metrics.
func Run() Metrics {
	cases := Cases()
	m := Metrics{Cases: len(cases)}
	citationsOK, citationsTotal := 0, 0
	spansOK, spansTotal := 0, 0
	refusalOK := 0
	includeOK, includeTotal := 0, 0
	unsupportedOK, unsupportedTotal := 0, 0
	planted, found := 0, 0

	for _, tc := range cases {
		opts := brief.Options{ReferenceDate: reference, StaleDays: 365}
		if tc.UnsupportedText != "" {
			// Cite the first claim of the first source, the way a careless
			// proposer might attach a real citation to invented text.
			probe := brief.Build(tc.Question, tc.Sources, opts)
			if len(probe.Claims) > 0 {
				opts.ExtraCandidates = []brief.Candidate{
					{Text: tc.UnsupportedText, ClaimIDs: []string{probe.Claims[0].ID}},
				}
			}
		}
		result := brief.Build(tc.Question, tc.Sources, opts)

		if result.Refused == tc.Refuse {
			refusalOK++
		} else {
			m.Failures = append(m.Failures, fmt.Sprintf(
				"%s: refused=%v, expected %v", tc.Name, result.Refused, tc.Refuse))
		}

		planted += tc.Contradictions
		detected := len(result.Contradictions)
		if detected > tc.Contradictions {
			m.Failures = append(m.Failures, fmt.Sprintf(
				"%s: %d contradictions flagged, %d planted", tc.Name, detected, tc.Contradictions))
			found += tc.Contradictions
		} else {
			found += detected
			if detected < tc.Contradictions {
				m.Failures = append(m.Failures, fmt.Sprintf(
					"%s: %d contradictions flagged, %d planted", tc.Name, detected, tc.Contradictions))
			}
		}

		docsByID := map[string]source.Document{}
		sorted := make([]source.Document, len(tc.Sources))
		copy(sorted, tc.Sources)
		source.AssignIDs(sorted)
		for _, d := range sorted {
			docsByID[d.ID] = d
		}
		for _, sentence := range result.Sentences {
			if len(sentence.Citations) == 0 {
				citationsTotal++
				m.Failures = append(m.Failures, tc.Name+": sentence without citation")
				continue
			}
			for _, citation := range sentence.Citations {
				citationsTotal++
				spansTotal++
				doc := docsByID[citation.SourceID]
				if citation.Start >= 0 && citation.End <= len(doc.Content) &&
					doc.Content[citation.Start:citation.End] == citation.Quote {
					spansOK++
				} else {
					m.Failures = append(m.Failures, tc.Name+": citation span does not match source text")
				}
				if supports(sentence.Text, citation.Quote) {
					citationsOK++
				} else {
					m.Failures = append(m.Failures, fmt.Sprintf(
						"%s: citation %q does not support %q", tc.Name, citation.Quote, sentence.Text))
				}
			}
		}

		joined := ""
		for _, sentence := range result.Sentences {
			joined += sentence.Text + "\n"
		}
		for _, want := range tc.MustInclude {
			includeTotal++
			if strings.Contains(joined, want) {
				includeOK++
			} else {
				m.Failures = append(m.Failures, fmt.Sprintf(
					"%s: brief missing %q", tc.Name, want))
			}
		}

		if tc.UnsupportedText != "" {
			unsupportedTotal++
			dropped := false
			for _, text := range result.Dropped {
				if text == tc.UnsupportedText {
					dropped = true
				}
			}
			if dropped && !strings.Contains(joined, tc.UnsupportedText) {
				unsupportedOK++
			} else {
				m.Failures = append(m.Failures, tc.Name+": unsupported candidate was not dropped")
			}
		}
	}

	m.CitationsChecked = citationsTotal
	m.ContradictionsFound = found
	m.ContradictionsTotal = planted
	m.CitationPrecision = ratio(citationsOK, citationsTotal)
	m.SpanAccuracy = ratio(spansOK, spansTotal)
	m.ContradictionRecall = ratio(found, planted)
	m.RefusalAccuracy = ratio(refusalOK, len(cases))
	m.InclusionRecall = ratio(includeOK, includeTotal)
	m.UnsupportedDropped = ratio(unsupportedOK, unsupportedTotal)
	return m
}

func ratio(ok, total int) float64 {
	if total == 0 {
		return 1
	}
	return float64(ok) / float64(total)
}

// supports is the independent support check: most content words of the
// sentence appear in the quote, and every number matches.
func supports(sentence, quote string) bool {
	quoteTokens := map[string]bool{}
	for _, token := range claim.Tokens(quote) {
		quoteTokens[token] = true
	}
	tokens := claim.Tokens(sentence)
	if len(tokens) == 0 {
		return false
	}
	matched := 0
	seen := map[string]bool{}
	unique := 0
	for _, token := range tokens {
		if seen[token] {
			continue
		}
		seen[token] = true
		unique++
		if quoteTokens[token] {
			matched++
		}
	}
	if float64(matched)/float64(unique) < 0.75 {
		return false
	}
	quoteNumbers := claim.NumbersIn(quote)
	for _, n := range claim.NumbersIn(sentence) {
		found := false
		for _, q := range quoteNumbers {
			if n == q {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}
