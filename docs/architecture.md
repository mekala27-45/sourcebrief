# Architecture

sourcebrief is a small pipeline with strict stage boundaries. Each stage
has one job, a plain data type at its edge, and tests beside it. The goal
is that any number in the output can be traced back to a byte range in a
file the user handed over.

## Stages

### internal/source

Loads `.md` and `.txt` files from one directory. Reads run on a bounded
worker pool, then documents are sorted by path and stamped `S1`, `S2`, and
so on. Sorting after concurrent work is the determinism contract for the
whole program: downstream stages never see completion order.

Front matter parsing is deliberately small. Title, date, and url are read
from `key: value` lines between `---` fences. An unclosed fence means the
whole file is body; guessing at metadata would corrupt spans. The document
keeps the full original content plus the body offset, so spans computed
against the body translate back into the original file.

Freshness lives here too. A document classifies itself against a reference
date and a stale threshold. Keeping the reference date an input, rather
than reading the clock inside the package, is what makes the demo and the
evaluation reproducible.

### internal/claim

Splits each body into sentences with exact byte spans. The splitter
handles decimal numbers, common abbreviations, headings, and list markers.
A claim whose span does not slice back to its own text is a bug, and tests
assert the round trip.

Structured parsing fills subject, attribute, and value when the sentence
shape is clear. Three normalizations do most of the work:

- Attribute nouns move out of the subject. "The price of the Aurora X2 is
  1450 dollars" becomes subject `aurora x2`, attribute `price`.
- Verb synonyms fold onto one attribute. `costs`, `lasts`, `holds`, and
  `weighs` become `price`, `duration`, `capacity`, and `weight`.
- A bare copula with a unit bearing value infers the attribute, so "The
  Aurora X2 is 1200 dollars" is still a price claim.

For object verbs (`support`, `contain`, `use`, and friends) the value is
part of the claim key. Supporting offline maps and supporting voice
control are different claims. Without this rule every feature list reads
as a pile of contradictions.

Extraction runs one goroutine per document and merges in source and span
order. Concurrency is a speed detail, never an ordering input.

### internal/graph

Builds nodes for sources and claims, `from_source` edges, and agreement or
contradiction edges between claims that share a key. Comparison is cross
source only.

The conflict rules are ordered from most to least certain: negation
mismatch, numeric disagreement with rounding tolerance and subset
softening, equal numbers with different distinctive words, then low word
overlap for text values. Each rule exists because a labeled case or a
demo source exercised it.

Pair conflicts fold into one flag per distinct value disagreement. The
grouping key uses a value signature of numbers plus distinctive words, so
"1200 dollars" and "$1200" group together while "March 2027" and
"April 2027" stay apart. The flag lists every claim on both sides.

### internal/brief

Owns the user visible decisions: relevance, selection, merging, refusal,
and the verification gate.

Relevance scoring weights question terms by rarity across the claim set.
One shared common word is not relevance; a single match only counts for
short questions or rare terms. A synonym table bridges question vocabulary
and normalized attribute names, and the attribute itself is searchable, so
"how much water does it hold" can meet a `capacity` claim.

Selection takes the top claims, then pulls in relevant contradiction
partners past the cap. Showing one side of a flagged disagreement alone
would be worse than a slightly long brief. Agreeing relevant claims merge
their citations into the sentence they corroborate. Negation is part of
the merge group.

Refusal is a result, not an error. No relevant claims, one relevant claim,
or one relevant source all refuse with a stated reason, unless the caller
explicitly allows a single source. The report and freshness flags still
print, so the refusal itself is informative.

The verification gate checks candidate sentences proposed from outside the
extractive path. Support means most content words appear in the cited
claims, every number matches, and negation is not invented. Failures are
dropped and listed. `CandidateGenerator` is the seam for a model backed
proposer; its output is untrusted until the gate passes it.

### internal/eval

Twenty two labeled cases with stated ground truth: planted contradiction
counts, refusal expectations, required brief content, and unsupported
candidates. The support checker here re-derives support from raw source
text rather than calling the brief gate, so the builder cannot grade its
own homework. Gates sit below measured scores with a small margin.

### cmd/sourcebrief

Flag parsing, text and JSON rendering, exit codes. Demo sources are
embedded with `go:embed` and mirror `examples/`, and the demo pins its
reference date, so `sourcebrief demo` prints the same brief on any day.

## Invariants

- Every brief sentence has at least one citation.
- Every citation span slices the original file back to the quoted text.
- Output order depends only on file names, source IDs, and spans, never on
  goroutine scheduling or input slice order.
- A flagged contradiction shows both sides in the brief when both sides
  are relevant.
- Unsupported candidate text is dropped and reported, never edited into
  shape.
- No network, no writes, no credentials. Standard library only.

## Where change goes

New sentence shapes belong in `internal/claim` with a structured field
test. New conflict rules belong in `internal/graph` with a labeled eval
case proving the rule fires and a nearby case proving it does not over
fire. New selection or refusal behavior belongs in `internal/brief`. If a
change needs two packages to move at once, the stage boundary is probably
in the wrong place and is worth rethinking first.
