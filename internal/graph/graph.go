// Package graph links claims, sources, and contradictions into one
// structure that the brief builder and the evaluation both read from.
//
// Nodes are sources and claims. Edges say a claim came from a source, two
// claims agree on the same subject and attribute, or two claims contradict
// each other. Contradiction detection lives here because it is a property
// of the claim set, not of any single claim.
package graph

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/mekala27-45/sourcebrief/internal/claim"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

// Node is a source or a claim in the graph.
type Node struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // source or claim
	Label string `json:"label"`
}

// Edge connects two nodes. Kind is from_source, agrees, or contradicts.
type Edge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// Contradiction records two claims from different sources that give
// conflicting values for the same subject and attribute.
type Contradiction struct {
	ID        string   `json:"id"`
	Subject   string   `json:"subject"`
	Attribute string   `json:"attribute"`
	ClaimA    string   `json:"claim_a"`
	ClaimB    string   `json:"claim_b"`
	SourceA   string   `json:"source_a"`
	SourceB   string   `json:"source_b"`
	ValueA    string   `json:"value_a"`
	ValueB    string   `json:"value_b"`
	ClaimIDs  []string `json:"claim_ids"`
	Reason    string   `json:"reason"`
}

// Graph is the built claim graph with deterministic node and edge order.
type Graph struct {
	Nodes          []Node          `json:"nodes"`
	Edges          []Edge          `json:"edges"`
	Contradictions []Contradiction `json:"contradictions"`
	claimsByID     map[string]claim.Claim
}

// Claim returns a claim by ID.
func (g *Graph) Claim(id string) (claim.Claim, bool) {
	c, ok := g.claimsByID[id]
	return c, ok
}

// ContradictionPartners returns the claim IDs that contradict the given
// claim, sorted.
func (g *Graph) ContradictionPartners(claimID string) []string {
	var partners []string
	for _, con := range g.Contradictions {
		if con.ClaimA == claimID {
			partners = append(partners, con.ClaimB)
		}
		if con.ClaimB == claimID {
			partners = append(partners, con.ClaimA)
		}
	}
	sort.Strings(partners)
	return partners
}

// Build constructs the graph. Claims are grouped by subject and attribute
// key, and every cross source pair inside a group is compared. Pairs from
// the same source are skipped: a source disagreeing with itself is an
// editing problem, not a cross source contradiction.
func Build(docs []source.Document, claims []claim.Claim) *Graph {
	g := &Graph{claimsByID: map[string]claim.Claim{}}
	for _, doc := range docs {
		g.Nodes = append(g.Nodes, Node{ID: doc.ID, Kind: "source", Label: doc.Title})
	}
	for _, c := range claims {
		g.Nodes = append(g.Nodes, Node{ID: c.ID, Kind: "claim", Label: c.Text})
		g.Edges = append(g.Edges, Edge{From: c.ID, To: c.SourceID, Kind: "from_source"})
		g.claimsByID[c.ID] = c
	}

	groups := map[string][]claim.Claim{}
	var keys []string
	for _, c := range claims {
		key := c.Key()
		if key == "" {
			continue
		}
		if _, seen := groups[key]; !seen {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], c)
	}
	sort.Strings(keys)

	for _, key := range keys {
		group := groups[key]
		sort.Slice(group, func(i, j int) bool { return group[i].ID < group[j].ID })
		for i := 0; i < len(group); i++ {
			for j := i + 1; j < len(group); j++ {
				a, b := group[i], group[j]
				if a.SourceID == b.SourceID {
					continue
				}
				if reason, conflict := Conflict(a, b); conflict {
					g.Contradictions = append(g.Contradictions, Contradiction{
						Subject:   a.Subject,
						Attribute: a.Attribute,
						ClaimA:    a.ID,
						ClaimB:    b.ID,
						SourceA:   a.SourceID,
						SourceB:   b.SourceID,
						ValueA:    a.Value,
						ValueB:    b.Value,
						Reason:    reason,
					})
					g.Edges = append(g.Edges, Edge{From: a.ID, To: b.ID, Kind: "contradicts"})
				} else {
					g.Edges = append(g.Edges, Edge{From: a.ID, To: b.ID, Kind: "agrees"})
				}
			}
		}
	}
	g.Contradictions = groupContradictions(g.Contradictions)
	sort.Slice(g.Contradictions, func(i, j int) bool {
		if g.Contradictions[i].Subject != g.Contradictions[j].Subject {
			return g.Contradictions[i].Subject < g.Contradictions[j].Subject
		}
		if g.Contradictions[i].Attribute != g.Contradictions[j].Attribute {
			return g.Contradictions[i].Attribute < g.Contradictions[j].Attribute
		}
		if g.Contradictions[i].ClaimA != g.Contradictions[j].ClaimA {
			return g.Contradictions[i].ClaimA < g.Contradictions[j].ClaimA
		}
		return g.Contradictions[i].ClaimB < g.Contradictions[j].ClaimB
	})
	for i := range g.Contradictions {
		g.Contradictions[i].ID = fmt.Sprintf("X%d", i+1)
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		if g.Edges[i].From != g.Edges[j].From {
			return g.Edges[i].From < g.Edges[j].From
		}
		if g.Edges[i].To != g.Edges[j].To {
			return g.Edges[i].To < g.Edges[j].To
		}
		return g.Edges[i].Kind < g.Edges[j].Kind
	})
	return g
}

// Conflict decides whether two claims with the same key disagree, and says
// why. The rules, in order:
//
//   - A negation mismatch is a conflict.
//   - When both values carry numbers, differing number sets are a conflict.
//     A set contained in the other is extra detail, not a conflict, and
//     numbers within one percent count as the same rounded figure.
//   - Equal numbers with different distinctive words still conflict, which
//     catches March 2026 against April 2026.
//   - Without numbers, values conflict when neither contains the other and
//     their word overlap is low.
func Conflict(a, b claim.Claim) (string, bool) {
	if a.Negated != b.Negated {
		return "one source negates the claim and the other does not", true
	}
	if len(a.Numbers) > 0 && len(b.Numbers) > 0 {
		if !numbersCompatible(a.Numbers, b.Numbers) {
			return fmt.Sprintf("numeric values differ: %s against %s",
				formatNumbers(a.Numbers), formatNumbers(b.Numbers)), true
		}
		wordsA, wordsB := valueWords(a.Value), valueWords(b.Value)
		if len(wordsA) > 0 && len(wordsB) > 0 &&
			!subset(wordsA, wordsB) && !subset(wordsB, wordsA) &&
			jaccard(wordsA, wordsB) < 0.34 {
			return fmt.Sprintf("values differ: %q against %q", a.Value, b.Value), true
		}
		return "", false
	}
	if a.Value == b.Value {
		return "", false
	}
	wordsA, wordsB := valueWords(a.Value), valueWords(b.Value)
	if subset(wordsA, wordsB) || subset(wordsB, wordsA) {
		return "", false
	}
	if jaccard(wordsA, wordsB) < 0.6 {
		return fmt.Sprintf("values differ: %q against %q", a.Value, b.Value), true
	}
	return "", false
}

// numbersCompatible reports whether two number sets can describe the same
// figure: equal within rounding tolerance, or one contained in the other.
func numbersCompatible(a, b []float64) bool {
	return numbersSubset(a, b) || numbersSubset(b, a)
}

func numbersSubset(small, large []float64) bool {
	used := make([]bool, len(large))
	for _, n := range small {
		found := false
		for i, m := range large {
			if used[i] {
				continue
			}
			if closeEnough(n, m) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func closeEnough(a, b float64) bool {
	if a == b {
		return true
	}
	scale := math.Max(math.Abs(a), math.Abs(b))
	if scale == 0 {
		return true
	}
	return math.Abs(a-b)/scale <= 0.01
}

func formatNumbers(numbers []float64) string {
	parts := make([]string, len(numbers))
	for i, n := range numbers {
		parts[i] = strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", n), "0"), ".")
	}
	return strings.Join(parts, ", ")
}

var valueSynonyms = map[string]string{
	"monthly": "month", "yearly": "year", "annually": "year",
	"hours": "hour", "kilograms": "kilogram",
	"percent": "percent",
}

var valueStopwords = map[string]bool{
	"per": true, "a": true, "an": true, "the": true, "of": true,
	"dollar": true, "dollars": true, "usd": true,
	"in": true, "on": true, "at": true, "to": true, "with": true,
}

// valueWords returns the distinctive words of a value with numbers and
// filler removed, for the text side of conflict checks.
func valueWords(value string) map[string]bool {
	words := map[string]bool{}
	for _, field := range strings.Fields(value) {
		field = strings.Trim(field, "$%.")
		if field == "" || valueStopwords[field] {
			continue
		}
		if len(claim.NumbersIn(field)) > 0 && !hasLetter(field) {
			continue
		}
		if synonym, ok := valueSynonyms[field]; ok {
			field = synonym
		}
		words[field] = true
	}
	return words
}

func hasLetter(s string) bool {
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}

func subset(small, large map[string]bool) bool {
	for word := range small {
		if !large[word] {
			return false
		}
	}
	return true
}

func jaccard(a, b map[string]bool) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1
	}
	intersection := 0
	for word := range a {
		if b[word] {
			intersection++
		}
	}
	union := len(a) + len(b) - intersection
	if union == 0 {
		return 1
	}
	return float64(intersection) / float64(union)
}

// groupContradictions folds pair level conflicts into one flag per distinct
// value disagreement. Three sources at 1200 dollars and one at 1450 dollars
// are one disagreement with four claims involved, not three flags.
func groupContradictions(pairs []Contradiction) []Contradiction {
	byKey := map[string]*Contradiction{}
	var order []string
	for _, pair := range pairs {
		sigA, sigB := valueSignature(pair.ValueA), valueSignature(pair.ValueB)
		if sigB < sigA {
			sigA, sigB = sigB, sigA
		}
		key := pair.Subject + "|" + pair.Attribute + "|" + sigA + "|" + sigB
		existing, ok := byKey[key]
		if !ok {
			copy := pair
			copy.ClaimIDs = []string{pair.ClaimA, pair.ClaimB}
			byKey[key] = &copy
			order = append(order, key)
			continue
		}
		for _, id := range []string{pair.ClaimA, pair.ClaimB} {
			found := false
			for _, have := range existing.ClaimIDs {
				if have == id {
					found = true
				}
			}
			if !found {
				existing.ClaimIDs = append(existing.ClaimIDs, id)
			}
		}
	}
	out := make([]Contradiction, 0, len(order))
	for _, key := range order {
		con := *byKey[key]
		sort.Strings(con.ClaimIDs)
		out = append(out, con)
	}
	return out
}

// valueSignature is the canonical form of a value for grouping: its numbers
// plus its distinctive words, sorted.
func valueSignature(value string) string {
	var words []string
	for word := range valueWords(value) {
		words = append(words, word)
	}
	sort.Strings(words)
	return formatNumbers(claim.NumbersIn(value)) + ":" + strings.Join(words, " ")
}
