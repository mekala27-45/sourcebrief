// Package claim extracts claims from source documents.
//
// Every claim keeps the exact byte span it came from, so a citation can be
// checked against the original file character for character. Where a
// sentence has a clear subject, attribute, and value shape, the claim also
// carries those fields in normalized form. That structure is what lets the
// graph package spot two sources disagreeing about the same thing.
package claim

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/mekala27-45/sourcebrief/internal/source"
)

// Claim is one sentence lifted from a source, with its exact span and, when
// the sentence shape allows it, a normalized subject, attribute, and value.
type Claim struct {
	ID         string    `json:"id"`
	SourceID   string    `json:"source_id"`
	SourceName string    `json:"source_title"`
	Text       string    `json:"text"`
	Start      int       `json:"span_start"`
	End        int       `json:"span_end"`
	Subject    string    `json:"subject,omitempty"`
	Attribute  string    `json:"attribute,omitempty"`
	Value      string    `json:"value,omitempty"`
	Numbers    []float64 `json:"numbers,omitempty"`
	Negated    bool      `json:"negated,omitempty"`
}

// Key groups claims that talk about the same subject and attribute. It is
// empty when the sentence did not parse into structured fields.
// objectAttributes are verbs whose value names a thing rather than a
// measurement. Supporting offline maps and supporting voice control are
// different claims, not a contradiction, so the value joins the key.
var objectAttributes = map[string]bool{
	"support": true, "contain": true, "offer": true, "use": true,
	"require": true, "serve": true, "run": true, "operate": true,
}

func (c Claim) Key() string {
	if c.Subject == "" || c.Attribute == "" {
		return ""
	}
	if objectAttributes[c.Attribute] {
		return c.Subject + "|" + c.Attribute + "|" + c.Value
	}
	return c.Subject + "|" + c.Attribute
}

// Structured reports whether the claim parsed into subject and attribute.
func (c Claim) Structured() bool { return c.Key() != "" }

// ExtractAll extracts claims from every document concurrently, one goroutine
// per document, then sorts the merged result by source and span. Output
// order is therefore identical on every run regardless of scheduling.
func ExtractAll(docs []source.Document) []Claim {
	perDoc := make([][]Claim, len(docs))
	var wg sync.WaitGroup
	for i, doc := range docs {
		wg.Add(1)
		go func(index int, d source.Document) {
			defer wg.Done()
			perDoc[index] = Extract(d)
		}(i, doc)
	}
	wg.Wait()
	var all []Claim
	for _, claims := range perDoc {
		all = append(all, claims...)
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].SourceID != all[j].SourceID {
			return sourceOrder(all[i].SourceID) < sourceOrder(all[j].SourceID)
		}
		return all[i].Start < all[j].Start
	})
	return all
}

func sourceOrder(id string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(id, "S"))
	if err != nil {
		return 1 << 30
	}
	return n
}

// Extract pulls claims out of one document in span order.
func Extract(doc source.Document) []Claim {
	spans := sentenceSpans(doc.Body)
	claims := make([]Claim, 0, len(spans))
	for _, span := range spans {
		text := strings.TrimSpace(doc.Body[span[0]:span[1]])
		// List markers are layout, not part of the claim.
		for _, marker := range []string{"- ", "* ", "> "} {
			text = strings.TrimPrefix(text, marker)
		}
		if len(strings.Fields(text)) < 3 {
			continue
		}
		// Recompute the span for the trimmed text so the quote matches the
		// claim text exactly.
		raw := doc.Body[span[0]:span[1]]
		lead := len(raw) - len(strings.TrimLeft(raw, " \t\r\n-*>"))
		start := doc.BodyOffset + span[0] + lead
		c := Claim{
			SourceID:   doc.ID,
			SourceName: doc.Title,
			Text:       text,
			Start:      start,
			End:        start + len(text),
		}
		parseStructure(&c)
		claims = append(claims, c)
	}
	for i := range claims {
		claims[i].ID = fmt.Sprintf("%s-C%d", doc.ID, i+1)
	}
	return claims
}

var abbreviations = map[string]bool{
	"dr": true, "mr": true, "mrs": true, "ms": true, "prof": true,
	"sr": true, "jr": true, "vs": true, "etc": true, "fig": true,
	"approx": true, "dept": true, "st": true,
}

// sentenceSpans returns [start, end) byte ranges for sentences in body.
// Headings are skipped. Decimal numbers and common abbreviations do not
// end a sentence.
func sentenceSpans(body string) [][2]int {
	var spans [][2]int
	start := -1
	lineStart := true
	heading := false
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if lineStart {
			heading = ch == '#'
			lineStart = false
		}
		if ch == '\n' {
			lineStart = true
			// A blank line ends a sentence that has no terminator, such as
			// a list item or a short note line.
			if start >= 0 && i+1 < len(body) && body[i+1] == '\n' {
				spans = append(spans, [2]int{start, i})
				start = -1
			}
			continue
		}
		if heading {
			continue
		}
		if start < 0 {
			if ch == ' ' || ch == '\t' || ch == '\r' {
				continue
			}
			start = i
		}
		if ch != '.' && ch != '!' && ch != '?' {
			continue
		}
		if ch == '.' {
			// Decimal point inside a number.
			if i > 0 && i+1 < len(body) && isDigit(body[i-1]) && isDigit(body[i+1]) {
				continue
			}
			// Abbreviation or initial, such as Dr. or J.
			word := trailingWord(body, i)
			if abbreviations[strings.ToLower(word)] || len(word) == 1 {
				continue
			}
		}
		// A terminator only ends the sentence at a word boundary.
		if i+1 < len(body) && body[i+1] != ' ' && body[i+1] != '\n' &&
			body[i+1] != '\t' && body[i+1] != '\r' && body[i+1] != '"' {
			continue
		}
		spans = append(spans, [2]int{start, i + 1})
		start = -1
	}
	if start >= 0 && strings.TrimSpace(body[start:]) != "" {
		spans = append(spans, [2]int{start, len(body)})
	}
	return spans
}

func trailingWord(s string, end int) string {
	start := end
	for start > 0 && isLetter(s[start-1]) {
		start--
	}
	return s[start:end]
}

func isDigit(b byte) bool  { return b >= '0' && b <= '9' }
func isLetter(b byte) bool { return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') }

var (
	headquarteredRe = regexp.MustCompile(`(?i)^(.+?)\s+(?:is|are)\s+headquartered\s+in\s+(.+)$`)
	locatedRe       = regexp.MustCompile(`(?i)^(.+?)\s+(?:is|are)\s+located\s+in\s+(.+)$`)
	negatedVerbRe   = regexp.MustCompile(`(?i)^(.+?)\s+does\s+not\s+(support|include|offer|contain|have|use|require)\s+(.+)$`)
	verbRe          = regexp.MustCompile(`(?i)^(.+?)\s+(costs|lasts|weighs|holds|stores|contains|has|supports|requires|uses|serves|employs|processes|handles|measures|reached|reports|offers|includes|operates|runs)\s+(.+)$`)
	copulaRe        = regexp.MustCompile(`(?i)^(.+?)\s+(is|are|was|were)\s+(not\s+)?(.+)$`)
	numberRe        = regexp.MustCompile(`-?\d[\d,]*(?:\.\d+)?`)
)

// attributeSynonyms folds different surface verbs onto one attribute name so
// "costs 120 dollars" and "the price of X is 120 dollars" land on one key.
var attributeSynonyms = map[string]string{
	"costs": "price", "cost": "price", "priced": "price",
	"lasts": "duration", "battery life": "duration", "runtime": "duration",
	"weighs": "weight", "headquartered": "headquarters",
	"located": "location", "holds": "capacity", "stores": "capacity",
	"has": "contain", "contains": "contain", "includes": "contain",
	"include": "contain", "supports": "support", "offers": "offer",
	"uses": "use", "requires": "require", "employs": "employ",
	"serves": "serve", "processes": "process", "handles": "handle",
	"measures": "measure", "reports": "report", "operates": "operate",
	"runs": "run",
}

// knownAttributeNouns are nouns that can lead a subject in the form
// "the price of X is ..." and should become the attribute instead.
var knownAttributeNouns = map[string]bool{
	"price": true, "cost": true, "battery life": true, "duration": true,
	"runtime": true, "capacity": true, "weight": true, "headquarters": true,
	"location": true, "release date": true, "version": true,
	"population": true, "revenue": true, "temperature": true, "range": true,
	"speed": true, "size": true, "height": true, "length": true,
	"width": true, "founding year": true, "salary": true, "rating": true,
}

// parseStructure fills Subject, Attribute, Value, Numbers, and Negated when
// the sentence shape is clear enough. Sentences that do not parse stay as
// plain claims and can still be cited, they just cannot contradict.
func parseStructure(c *Claim) {
	text := strings.TrimRight(strings.TrimSpace(c.Text), ".!?")
	var subject, attribute, value string
	negated := false

	switch {
	case headquarteredRe.MatchString(text):
		m := headquarteredRe.FindStringSubmatch(text)
		subject, attribute, value = m[1], "headquarters", m[2]
	case locatedRe.MatchString(text):
		m := locatedRe.FindStringSubmatch(text)
		subject, attribute, value = m[1], "location", m[2]
	case negatedVerbRe.MatchString(text):
		m := negatedVerbRe.FindStringSubmatch(text)
		subject, attribute, value = m[1], strings.ToLower(m[2]), m[3]
		negated = true
	case verbRe.MatchString(text):
		m := verbRe.FindStringSubmatch(text)
		subject, attribute, value = m[1], strings.ToLower(m[2]), m[3]
	case copulaRe.MatchString(text):
		m := copulaRe.FindStringSubmatch(text)
		subject, value = m[1], m[4]
		negated = strings.TrimSpace(m[3]) != ""
		attribute = "is"
	default:
		return
	}

	subject = cleanSubject(subject)
	// "The price of the Aurora X2" becomes subject Aurora X2, attribute
	// price. This is the step that lets differently worded sources meet on
	// the same key.
	if noun, entity, ok := splitAttributeNoun(subject); ok {
		attribute = noun
		subject = entity
	}
	if synonym, ok := attributeSynonyms[attribute]; ok {
		attribute = synonym
	}
	// A bare copula with a unit bearing value still names an attribute:
	// "The Aurora X2 is 1200 dollars" is a price claim.
	if attribute == "is" {
		if inferred := inferAttribute(value); inferred != "" {
			attribute = inferred
		}
	}
	// "The Aurora X2 battery lasts ..." and "the battery life of the
	// Aurora X2 is ..." must land on one subject.
	if attribute == "duration" {
		subject = strings.TrimSuffix(strings.TrimSpace(subject), " battery")
		subject = strings.TrimSuffix(strings.TrimSpace(subject), " Battery")
	}
	subject = Normalize(subject)
	value = Normalize(value)
	if subject == "" || value == "" || len(strings.Fields(subject)) > 8 {
		return
	}
	c.Subject = subject
	c.Attribute = attribute
	c.Value = value
	c.Negated = negated
	c.Numbers = NumbersIn(value)
}

func splitAttributeNoun(subject string) (string, string, bool) {
	lower := strings.ToLower(subject)
	idx := strings.Index(lower, " of ")
	if idx < 0 {
		return "", "", false
	}
	noun := Normalize(subject[:idx])
	entity := strings.TrimSpace(subject[idx+4:])
	if !knownAttributeNouns[noun] || entity == "" {
		return "", "", false
	}
	if synonym, ok := attributeSynonyms[noun]; ok {
		noun = synonym
	}
	return noun, entity, true
}

func inferAttribute(value string) string {
	lower := strings.ToLower(value)
	switch {
	case strings.Contains(lower, "dollar") || strings.Contains(lower, "$"):
		return "price"
	case strings.Contains(lower, "hour"):
		return "duration"
	case strings.Contains(lower, "kilogram") || strings.Contains(lower, " kg"):
		return "weight"
	case strings.Contains(lower, "percent") || strings.Contains(lower, "%"):
		return "rate"
	default:
		return ""
	}
}

// cleanSubject strips lead in clauses such as "As of March 2026, ..." and
// "According to the vendor, ..." so the subject is the thing itself.
func cleanSubject(subject string) string {
	subject = strings.TrimSpace(subject)
	lower := strings.ToLower(subject)
	for _, prefix := range []string{"as of ", "according to ", "in ", "on ", "by "} {
		if strings.HasPrefix(lower, prefix) {
			if comma := strings.Index(subject, ","); comma >= 0 {
				subject = strings.TrimSpace(subject[comma+1:])
				lower = strings.ToLower(subject)
			}
			break
		}
	}
	return subject
}

var punctuationRe = regexp.MustCompile(`[^a-z0-9$%. ]+`)

// Normalize lowercases text, drops articles and punctuation, and collapses
// whitespace. It is the shared normal form for subjects, values, and
// duplicate detection.
func Normalize(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	text = punctuationRe.ReplaceAllString(text, " ")
	fields := strings.Fields(text)
	kept := fields[:0]
	for _, field := range fields {
		if field == "the" || field == "a" || field == "an" {
			continue
		}
		kept = append(kept, field)
	}
	return strings.Join(kept, " ")
}

// NumbersIn returns every number in text, in order, with thousands
// separators removed.
func NumbersIn(text string) []float64 {
	matches := numberRe.FindAllString(text, -1)
	if len(matches) == 0 {
		return nil
	}
	numbers := make([]float64, 0, len(matches))
	for _, match := range matches {
		cleaned := strings.ReplaceAll(match, ",", "")
		if n, err := strconv.ParseFloat(cleaned, 64); err == nil {
			numbers = append(numbers, n)
		}
	}
	return numbers
}

// Stopwords are dropped before relevance scoring and support checks.
var Stopwords = map[string]bool{
	"the": true, "a": true, "an": true, "and": true, "or": true, "of": true,
	"to": true, "in": true, "on": true, "for": true, "with": true,
	"is": true, "are": true, "was": true, "were": true, "be": true,
	"what": true, "how": true, "much": true, "many": true, "does": true,
	"do": true, "did": true, "when": true, "where": true, "which": true,
	"who": true, "why": true, "can": true, "should": true, "it": true,
	"its": true, "this": true, "that": true, "at": true, "by": true,
	"from": true, "as": true, "than": true, "then": true, "there": true,
}

// Tokens returns normalized content tokens with a light stem so cost and
// costs, last and lasts, meet during scoring.
func Tokens(text string) []string {
	var tokens []string
	for _, field := range strings.Fields(Normalize(text)) {
		field = strings.Trim(field, "$%.")
		if field == "" || Stopwords[field] {
			continue
		}
		tokens = append(tokens, Stem(field))
	}
	return tokens
}

// Stem trims common English suffixes. It is deliberately small and
// predictable rather than a full stemmer.
func Stem(word string) string {
	switch {
	case len(word) > 5 && strings.HasSuffix(word, "ing"):
		return word[:len(word)-3]
	case len(word) > 4 && strings.HasSuffix(word, "es"):
		return word[:len(word)-2]
	case len(word) > 3 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss"):
		return word[:len(word)-1]
	default:
		return word
	}
}
