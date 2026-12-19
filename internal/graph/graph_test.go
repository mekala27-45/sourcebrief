package graph

import (
	"testing"

	"github.com/mekala27-45/sourcebrief/internal/claim"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

func buildFrom(bodies ...string) *Graph {
	var docs []source.Document
	for i, body := range bodies {
		docs = append(docs, source.Parse(string(rune('a'+i))+".md", body+"\n"))
	}
	source.AssignIDs(docs)
	return Build(docs, claim.ExtractAll(docs))
}

func TestNumericContradiction(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 costs 1200 dollars.",
		"The price of the Aurora X2 is 1450 dollars.",
	)
	if len(g.Contradictions) != 1 {
		t.Fatalf("contradictions = %+v", g.Contradictions)
	}
	con := g.Contradictions[0]
	if con.Subject != "aurora x2" || con.Attribute != "price" {
		t.Errorf("subject/attribute = %q/%q", con.Subject, con.Attribute)
	}
	if len(con.ClaimIDs) != 2 {
		t.Errorf("claim ids = %v", con.ClaimIDs)
	}
}

func TestAgreeingFormatsDoNotContradict(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 plan costs 120 dollars per month.",
		"The Aurora X2 plan costs $120 monthly.",
	)
	if len(g.Contradictions) != 0 {
		t.Errorf("contradictions = %+v", g.Contradictions)
	}
}

func TestGroupedContradictionCountsOnce(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 costs 1200 dollars.",
		"The Aurora X2 costs 1450 dollars.",
		"The Aurora X2 costs 1200 dollars.",
		"The Aurora X2 costs 1200 dollars.",
	)
	if len(g.Contradictions) != 1 {
		t.Fatalf("contradictions = %d, want 1 grouped flag", len(g.Contradictions))
	}
	if len(g.Contradictions[0].ClaimIDs) != 4 {
		t.Errorf("claim ids = %v, want all four claims", g.Contradictions[0].ClaimIDs)
	}
}

func TestSameSourceDisagreementIgnored(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 battery lasts 18 hours. The Aurora X2 battery lasts 14 hours in cold weather.",
		"The Aurora X2 costs 1200 dollars.",
	)
	if len(g.Contradictions) != 0 {
		t.Errorf("contradictions = %+v", g.Contradictions)
	}
}

func TestNegationContradiction(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 supports offline maps. The Aurora X2 supports voice control.",
		"The Aurora X2 does not support offline maps.",
	)
	if len(g.Contradictions) != 1 {
		t.Fatalf("contradictions = %+v", g.Contradictions)
	}
}

func TestMonthConflictWithSameYear(t *testing.T) {
	g := buildFrom(
		"The release date of the Aurora X3 is March 2027.",
		"The release date of the Aurora X3 is April 2027.",
	)
	if len(g.Contradictions) != 1 {
		t.Errorf("contradictions = %+v", g.Contradictions)
	}
}

func TestExtraDetailIsNotConflict(t *testing.T) {
	g := buildFrom(
		"The DockPro supports 2 ports.",
		"The DockPro supports 2 USB ports and 1 HDMI port.",
	)
	// Different object values land on different keys, so no pair is even
	// compared. Either way there must be no contradiction flag.
	if len(g.Contradictions) != 0 {
		t.Errorf("contradictions = %+v", g.Contradictions)
	}
}

func TestRoundedNumbersAgree(t *testing.T) {
	g := buildFrom(
		"Acme Robotics employs 400 people.",
		"Acme Robotics employs 403 people.",
	)
	if len(g.Contradictions) != 0 {
		t.Errorf("contradictions = %+v", g.Contradictions)
	}
}

func TestGraphStructure(t *testing.T) {
	g := buildFrom(
		"The Aurora X2 costs 1200 dollars.",
		"The Aurora X2 costs 1450 dollars.",
	)
	sources, claims := 0, 0
	for _, node := range g.Nodes {
		switch node.Kind {
		case "source":
			sources++
		case "claim":
			claims++
		}
	}
	if sources != 2 || claims != 2 {
		t.Errorf("nodes: %d sources, %d claims", sources, claims)
	}
	kinds := map[string]int{}
	for _, edge := range g.Edges {
		kinds[edge.Kind]++
	}
	if kinds["from_source"] != 2 || kinds["contradicts"] != 1 {
		t.Errorf("edge kinds = %v", kinds)
	}
	partners := g.ContradictionPartners("S1-C1")
	if len(partners) != 1 || partners[0] != "S2-C1" {
		t.Errorf("partners = %v", partners)
	}
	if _, ok := g.Claim("S2-C1"); !ok {
		t.Error("claim lookup failed")
	}
}
