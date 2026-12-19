// Package brief turns a question and a set of sources into a cited brief.
//
// The default brief is extractive: every sentence is a claim lifted from a
// source, so the citation supports the sentence by construction. Callers
// can also hand in candidate sentences through a CandidateGenerator, for
// example from a model adapter. Candidates are checked against
// their cited claims and dropped when the citation does not support them.
// Unsupported text is removed, never smoothed over.
//
// When the evidence is too thin, the result is a refusal with a plain
// explanation instead of a brief built on one source or on claims that do
// not answer the question.
package brief

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/mekala27-45/sourcebrief/internal/claim"
	"github.com/mekala27-45/sourcebrief/internal/graph"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

// Options controls brief building. Zero values get sensible defaults.
type Options struct {
	ReferenceDate     time.Time // freshness is judged against this date
	StaleDays         int       // age past which a source is stale, default 365
	MaxSentences      int       // brief length cap, default 6
	AllowSingleSource bool      // build a brief from one relevant source
	ExtraCandidates   []Candidate
}

// Candidate is a sentence proposed from outside the extractive path, with
// the claim IDs it claims as support. It only enters the brief when the
// cited claims actually support it.
type Candidate struct {
	Text     string
	ClaimIDs []string
}

// CandidateGenerator is the seam for a model backed sentence proposer. The
// brief builder treats its output as untrusted until verified.
type CandidateGenerator interface {
	Candidates(question string, claims []claim.Claim) []Candidate
}

// Citation links a brief sentence to an exact span in one source.
type Citation struct {
	SourceID string `json:"source_id"`
	Title    string `json:"title"`
	Date     string `json:"date,omitempty"`
	URL      string `json:"url,omitempty"`
	Path     string `json:"path,omitempty"`
	ClaimID  string `json:"claim_id"`
	Start    int    `json:"span_start"`
	End      int    `json:"span_end"`
	Quote    string `json:"quote"`
}

// Sentence is one brief sentence with its citations. A sentence with no
// citations never appears in a finished brief.
type Sentence struct {
	Text      string     `json:"text"`
	Citations []Citation `json:"citations"`
}

// FreshnessFlag reports the freshness class of one source.
type FreshnessFlag struct {
	SourceID string `json:"source_id"`
	Title    string `json:"title"`
	Date     string `json:"date,omitempty"`
	AgeDays  *int   `json:"age_days,omitempty"`
	Status   string `json:"status"`
}

// Report carries run counts and timing for observability.
type Report struct {
	Sources         int   `json:"sources"`
	Claims          int   `json:"claims"`
	Structured      int   `json:"structured_claims"`
	RelevantClaims  int   `json:"relevant_claims"`
	RelevantSources int   `json:"relevant_sources"`
	Contradictions  int   `json:"contradictions"`
	StaleSources    int   `json:"stale_sources"`
	Dropped         int   `json:"dropped_unsupported"`
	DurationMillis  int64 `json:"duration_ms"`
}

// Result is the finished brief, or a refusal when Refused is true.
type Result struct {
	Question       string                `json:"question"`
	ReferenceDate  string                `json:"reference_date"`
	Refused        bool                  `json:"refused"`
	Warnings       []string              `json:"warnings,omitempty"`
	Sentences      []Sentence            `json:"sentences"`
	Contradictions []graph.Contradiction `json:"contradictions"`
	Freshness      []FreshnessFlag       `json:"freshness"`
	Dropped        []string              `json:"dropped_unsupported,omitempty"`
	Graph          *graph.Graph          `json:"-"`
	Claims         []claim.Claim         `json:"-"`
	Report         Report                `json:"report"`
}

// Build runs the full pipeline: concurrent claim extraction, graph
// building, relevance ranking, sentence selection with citation merging,
// candidate verification, and freshness checks. Ordering is deterministic
// at every stage.
func Build(question string, docs []source.Document, opts Options) Result {
	started := time.Now()
	if opts.ReferenceDate.IsZero() {
		opts.ReferenceDate = time.Now()
	}
	if opts.StaleDays <= 0 {
		opts.StaleDays = 365
	}
	if opts.MaxSentences <= 0 {
		opts.MaxSentences = 6
	}

	// Work on a sorted copy so callers cannot change output order by
	// handing documents in completion order.
	sorted := make([]source.Document, len(docs))
	copy(sorted, docs)
	source.AssignIDs(sorted)
	docsByID := map[string]source.Document{}
	for _, doc := range sorted {
		docsByID[doc.ID] = doc
	}

	claims := claim.ExtractAll(sorted)
	g := graph.Build(sorted, claims)

	result := Result{
		Question:      question,
		ReferenceDate: opts.ReferenceDate.Format("2006-01-02"),
		Sentences:     []Sentence{},
		Graph:         g,
		Claims:        claims,
	}
	if g.Contradictions != nil {
		result.Contradictions = g.Contradictions
	} else {
		result.Contradictions = []graph.Contradiction{}
	}

	stale := 0
	for _, doc := range sorted {
		flag := FreshnessFlag{
			SourceID: doc.ID,
			Title:    doc.Title,
			Date:     doc.DateText,
			Status:   doc.Freshness(opts.ReferenceDate, opts.StaleDays),
		}
		if age, ok := doc.AgeDays(opts.ReferenceDate); ok {
			flag.AgeDays = &age
		}
		if flag.Status == "stale" {
			stale++
		}
		result.Freshness = append(result.Freshness, flag)
	}

	ranked := rankClaims(question, claims)
	relevantSources := map[string]bool{}
	for _, scored := range ranked {
		relevantSources[scored.claim.SourceID] = true
	}

	structured := 0
	for _, c := range claims {
		if c.Structured() {
			structured++
		}
	}
	result.Report = Report{
		Sources:         len(sorted),
		Claims:          len(claims),
		Structured:      structured,
		RelevantClaims:  len(ranked),
		RelevantSources: len(relevantSources),
		Contradictions:  len(g.Contradictions),
		StaleSources:    stale,
	}

	// Refusal rules. A brief needs claims that answer the question, and by
	// default it needs them from at least two sources so no single source
	// carries the answer alone.
	switch {
	case len(ranked) == 0:
		result.Refused = true
		result.Warnings = append(result.Warnings,
			"No source claim answers this question. Add sources that cover the question or rephrase it.")
	case len(ranked) < 2:
		result.Refused = true
		result.Warnings = append(result.Warnings,
			"Only one relevant claim was found. That is too thin to brief from.")
	case len(relevantSources) < 2 && !opts.AllowSingleSource:
		result.Refused = true
		result.Warnings = append(result.Warnings,
			"Relevant claims come from a single source. Add a second source or pass --allow-single-source.")
	}
	if result.Refused {
		result.Report.DurationMillis = time.Since(started).Milliseconds()
		return result
	}
	if len(relevantSources) < 2 {
		result.Warnings = append(result.Warnings,
			"Thin evidence: this brief rests on a single source.")
	}

	selected := selectClaims(ranked, g, opts.MaxSentences)
	result.Sentences = sentencesFor(selected, ranked, docsByID)

	// Candidate sentences from outside the extractive path must earn their
	// place. Each one is verified against its cited claims.
	claimsByID := map[string]claim.Claim{}
	for _, c := range claims {
		claimsByID[c.ID] = c
	}
	for _, candidate := range opts.ExtraCandidates {
		var cited []claim.Claim
		for _, id := range candidate.ClaimIDs {
			if c, ok := claimsByID[id]; ok {
				cited = append(cited, c)
			}
		}
		if len(cited) == 0 || !VerifySentence(candidate.Text, cited) {
			result.Dropped = append(result.Dropped, candidate.Text)
			continue
		}
		sentence := Sentence{Text: ensurePeriod(candidate.Text)}
		for _, c := range cited {
			sentence.Citations = append(sentence.Citations, citationFor(c, docsByID[c.SourceID]))
		}
		result.Sentences = append(result.Sentences, sentence)
	}
	result.Report.Dropped = len(result.Dropped)

	if stale > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"%d of %d sources are stale against %s (older than %d days).",
			stale, len(sorted), result.ReferenceDate, opts.StaleDays))
	}
	if len(result.Contradictions) > 0 {
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"%d contradiction(s) flagged. Both sides are shown with citations; no winner was picked.",
			len(result.Contradictions)))
	}
	result.Report.DurationMillis = time.Since(started).Milliseconds()
	return result
}

type scoredClaim struct {
	claim claim.Claim
	score float64
}

// rankClaims scores claims against the question with inverse document
// frequency weighting, so a rare shared term counts for more than a common
// one. Ties break on claim ID, keeping the order stable.
func rankClaims(question string, claims []claim.Claim) []scoredClaim {
	questionTokens := expandSynonyms(uniqueTokens(claim.Tokens(question)))
	if len(questionTokens) == 0 || len(claims) == 0 {
		return nil
	}
	docFreq := map[string]int{}
	claimTokens := make([]map[string]bool, len(claims))
	for i, c := range claims {
		set := map[string]bool{}
		for _, token := range claim.Tokens(c.Text) {
			set[token] = true
		}
		// The normalized attribute is searchable too, so a question about
		// holding water can meet a capacity claim.
		if c.Attribute != "" {
			set[claim.Stem(c.Attribute)] = true
		}
		claimTokens[i] = set
		for token := range set {
			docFreq[token]++
		}
	}
	var ranked []scoredClaim
	for i, c := range claims {
		matched := 0
		score := 0.0
		for _, token := range questionTokens {
			if claimTokens[i][token] {
				matched++
				score += math.Log(1 + float64(len(claims))/float64(docFreq[token]))
			}
		}
		if matched == 0 {
			continue
		}
		// One shared common word is not relevance. A single match only
		// counts when the question is short or the term is rare.
		if matched == 1 && len(questionTokens) > 2 {
			rare := false
			for _, token := range questionTokens {
				if claimTokens[i][token] && docFreq[token] <= 2 {
					rare = true
				}
			}
			if !rare {
				continue
			}
		}
		if c.Structured() {
			score += 0.25
		}
		ranked = append(ranked, scoredClaim{claim: c, score: score})
	}
	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		return ranked[i].claim.ID < ranked[j].claim.ID
	})
	return ranked
}

func uniqueTokens(tokens []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, token := range tokens {
		if !seen[token] {
			seen[token] = true
			out = append(out, token)
		}
	}
	return out
}

// selectClaims takes the top ranked claims up to the cap. When a selected
// claim has a contradiction partner that is also relevant, the partner is
// pulled in too, even past the cap, so the brief never shows one side of a
// disagreement alone.
func selectClaims(ranked []scoredClaim, g *graph.Graph, max int) []claim.Claim {
	relevant := map[string]claim.Claim{}
	for _, scored := range ranked {
		relevant[scored.claim.ID] = scored.claim
	}
	var selected []claim.Claim
	chosen := map[string]bool{}
	for _, scored := range ranked {
		if len(selected) >= max {
			break
		}
		selected = append(selected, scored.claim)
		chosen[scored.claim.ID] = true
	}
	var partners []claim.Claim
	for _, c := range selected {
		for _, partnerID := range g.ContradictionPartners(c.ID) {
			if partner, ok := relevant[partnerID]; ok && !chosen[partnerID] {
				partners = append(partners, partner)
				chosen[partnerID] = true
			}
		}
	}
	sort.Slice(partners, func(i, j int) bool { return partners[i].ID < partners[j].ID })
	return append(selected, partners...)
}

// sentencesFor merges claims that say the same thing into one sentence with
// several citations. Sameness is same key and same normalized value, or
// identical normalized text for unstructured claims.
// groupOf identifies claims that say the same thing. Negation is part of
// the group: "supports offline maps" and "does not support offline maps"
// must never merge into one sentence.
func groupOf(c claim.Claim) string {
	group := c.Key() + "=" + c.Value
	if c.Key() == "" {
		group = "text=" + claim.Normalize(c.Text)
	}
	if c.Negated {
		group += "|negated"
	}
	return group
}

func sentencesFor(selected []claim.Claim, ranked []scoredClaim, docsByID map[string]source.Document) []Sentence {
	var sentences []Sentence
	indexByGroup := map[string]int{}
	cited := map[string]bool{}
	addCitation := func(index int, c claim.Claim) {
		if cited[c.ID] {
			return
		}
		cited[c.ID] = true
		sentences[index].Citations = append(
			sentences[index].Citations, citationFor(c, docsByID[c.SourceID]))
	}
	for _, c := range selected {
		group := groupOf(c)
		if index, ok := indexByGroup[group]; ok {
			addCitation(index, c)
			continue
		}
		indexByGroup[group] = len(sentences)
		sentences = append(sentences, Sentence{Text: ensurePeriod(c.Text)})
		addCitation(len(sentences)-1, c)
	}
	// Corroboration: relevant claims that agree with a brief sentence add
	// their citation even when the sentence cap kept them out as sentences.
	for _, scored := range ranked {
		if index, ok := indexByGroup[groupOf(scored.claim)]; ok {
			addCitation(index, scored.claim)
		}
	}
	for i := range sentences {
		sort.Slice(sentences[i].Citations, func(a, b int) bool {
			return sentences[i].Citations[a].ClaimID < sentences[i].Citations[b].ClaimID
		})
	}
	return sentences
}

func citationFor(c claim.Claim, doc source.Document) Citation {
	return Citation{
		SourceID: c.SourceID,
		Title:    doc.Title,
		Date:     doc.DateText,
		URL:      doc.URL,
		Path:     doc.Path,
		ClaimID:  c.ID,
		Start:    c.Start,
		End:      c.End,
		Quote:    c.Text,
	}
}

func ensurePeriod(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return text
	}
	last := text[len(text)-1]
	if last == '.' || last == '!' || last == '?' {
		return text
	}
	return text + "."
}

// VerifySentence checks whether cited claims support a sentence. Support
// means most content words appear in the cited text, every number in the
// sentence appears in the citations, and negation matches. This is the
// gate candidate sentences must pass.
func VerifySentence(text string, cited []claim.Claim) bool {
	if len(cited) == 0 {
		return false
	}
	citedTokens := map[string]bool{}
	var citedNumbers []float64
	citedNegated := false
	for _, c := range cited {
		for _, token := range claim.Tokens(c.Text) {
			citedTokens[token] = true
		}
		citedNumbers = append(citedNumbers, claim.NumbersIn(c.Text)...)
		if c.Negated || hasNegation(c.Text) {
			citedNegated = true
		}
	}
	tokens := uniqueTokens(claim.Tokens(text))
	if len(tokens) == 0 {
		return false
	}
	matched := 0
	for _, token := range tokens {
		if citedTokens[token] {
			matched++
		}
	}
	if float64(matched)/float64(len(tokens)) < 0.75 {
		return false
	}
	for _, n := range claim.NumbersIn(text) {
		found := false
		for _, m := range citedNumbers {
			if n == m {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if hasNegation(text) != citedNegated && hasNegation(text) {
		return false
	}
	return true
}

func hasNegation(text string) bool {
	for _, field := range strings.Fields(claim.Normalize(text)) {
		if field == "not" || field == "no" || field == "never" || field == "none" {
			return true
		}
	}
	return false
}

// questionSynonyms bridges everyday question words and normalized attribute
// names. It is a short hand kept list, not a thesaurus.
var questionSynonyms = map[string][]string{
	"hold": {"capacity"}, "capacity": {"hold"},
	"cost": {"price"}, "price": {"cost"},
	"last": {"duration"}, "long": {"duration"},
	"weigh": {"weight"}, "weight": {"weigh"},
	"headquartered": {"headquarters"}, "headquarters": {"headquartered"},
	"located": {"location"}, "location": {"located"},
	"employ": {"employee"}, "population": {"people"},
}

func expandSynonyms(tokens []string) []string {
	expanded := make([]string, 0, len(tokens))
	seen := map[string]bool{}
	for _, token := range tokens {
		for _, candidate := range append([]string{token}, questionSynonyms[token]...) {
			if !seen[candidate] {
				seen[candidate] = true
				expanded = append(expanded, candidate)
			}
		}
	}
	return expanded
}
