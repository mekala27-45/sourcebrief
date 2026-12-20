# sourcebrief

A research brief builder that shows its work. You give it a question and a
folder of local source documents. It extracts claims from the sources,
links every claim to the exact span it came from, flags where sources
contradict each other, checks how fresh each source is, and writes a brief
where every sentence carries citations. When the evidence is too thin, it
refuses and says why instead of writing around the gap.

I built this for the moment in research where five tabs disagree and I no
longer remember which number came from where. The brief is extractive by
default: sentences are claims lifted from the sources, so a citation
supports its sentence by construction. Sentence candidates from outside
that path, for example from a model adapter, go through a verification
gate and get dropped when their citations do not support them.

Live demo: https://mekala27-45.github.io/sourcebrief/

## Quickstart

Requires Go 1.27 or newer. Standard library only, no modules to fetch.

```sh
go run ./cmd/sourcebrief demo
go run ./cmd/sourcebrief eval
go test ./...
```

Brief your own sources:

```sh
go run ./cmd/sourcebrief brief \
  --question "How much does the Aurora X2 cost, how long does the Aurora X2 battery last, and does the Aurora X2 support offline maps?" \
  --sources examples \
  --as-of 2026-12-19
```

Add `--json` to any command for machine readable output. Other flags:
`--stale-days N` sets the freshness threshold (default 365),
`--max-sentences N` caps brief length (default 6), and
`--allow-single-source` permits a brief that rests on one relevant source,
with a thin evidence warning attached.

## Source format

Sources are `.md` or `.txt` files in one directory. Metadata sits in a
small front matter block. The `url` is a citation label only; nothing is
fetched.

```markdown
---
title: Aurora X2 vendor specification
date: 2026-11-02
url: https://example.com/aurora-x2/specification
---
The Aurora X2 costs 1200 dollars.
The Aurora X2 battery lasts 18 hours.
```

Files without front matter still load, with the file name as the title and
an unknown date. A file named `question.txt` in the directory is treated
as the research question, not as a source. The `examples/` directory has
four sources about one product that disagree on price, battery life, and
offline maps, plus one stale report, so the demo exercises every flag.

## How it works

```text
question + source directory
        |
        v
  source loading          concurrent reads, sorted before IDs are assigned
        |
        v
  claim extraction        one goroutine per source, exact byte spans kept
        |
        v
  claim graph             claims grouped by subject and attribute,
        |                 agreement and contradiction edges
        v
  relevance ranking       question terms weighted by rarity across claims
        |
        v
  brief assembly          top claims, contradiction partners pulled in,
        |                 agreeing claims merged into shared citations
        v
  verification gate       outside candidate sentences checked or dropped
        |
        v
  brief + contradictions + freshness flags + run report
```

Claim linking. Each claim records the byte span `[start, end)` of its
sentence in the original file, front matter included. The citation quote
is that exact slice. The evaluation re-reads the raw source text and
checks every span character for character, so a span bug cannot hide.

Structured claims. Where a sentence has a clear shape, extraction also
fills a normalized subject, attribute, and value. Wording differences are
folded onto one key: "The Aurora X2 costs 1200 dollars", "The price of the
Aurora X2 is 1450 dollars", and "The Aurora X2 is 1200 dollars" all land
on subject `aurora x2`, attribute `price`. Verb synonyms fold the same
way, so `lasts` and `battery life of` meet on `duration`, and `holds`
meets `capacity of`. For verbs whose value names a thing rather than a
measurement, such as `supports offline maps`, the value joins the key, so
supporting two different features never reads as a contradiction.

Contradiction detection. Claims sharing a key are compared across sources.
A negation mismatch is a conflict. When both values carry numbers,
differing number sets conflict, with two softening rules: numbers within
one percent count as the same rounded figure, and a number set contained
in the other is extra detail rather than disagreement. Equal numbers with
different distinctive words still conflict, which catches March 2027
against April 2027. Without numbers, values conflict when neither contains
the other and word overlap is low. Pair level conflicts fold into one flag
per distinct value disagreement, listing every claim involved, so three
sources at one price and one at another produce one flag, not three.
A source disagreeing with itself is not flagged; that is an editing
problem, not a cross source contradiction.

Brief assembly. Claims are ranked against the question with rarity
weighting, so a rare shared term counts for more than a common one, and a
small synonym table bridges question words and attribute names ("hold"
meets `capacity`, "cost" meets `price`). The top claims become sentences.
If a selected claim has a contradiction partner that is also relevant, the
partner is pulled in even past the sentence cap, so the brief never shows
one side of a disagreement alone. Claims that agree with a brief sentence
add their citations to it. Negated claims never merge with positive ones.

Refusal. The brief refuses when no claim answers the question, when only
one relevant claim exists, or when relevant claims come from a single
source and `--allow-single-source` was not passed. A refusal prints the
reason plus the freshness and run report, so the next step is obvious.

Freshness. Each source is classed fresh, aging, stale, future dated, or
unknown date against the reference date (`--as-of`, default today; the
demo pins 2026-12-19 so its output never drifts). Stale sources still
contribute claims, but they are flagged in the output and counted in a
warning. Nothing is silently dropped for age.

Determinism. Source files are read by a worker pool and claims are
extracted one goroutine per source, but results are sorted by file name,
source ID, and span before anything downstream sees them. Shuffling the
input order produces byte identical briefs, and a test holds that line.

## Evaluation

`go run ./cmd/sourcebrief eval` runs 22 labeled cases: planted price,
duration, capacity, weight, population, version, percent, release month,
headquarters, and negation conflicts; agreeing sources in different
formats; rounded numbers; extra detail that is not a conflict; thin and
irrelevant evidence that must refuse; and unsupported candidate sentences
that must drop. The checker re-derives citation support from raw source
text instead of trusting the brief builder.

Measured on the current code:

```text
Evaluation over 22 labeled cases
  citation precision    1.000  (71 citations checked, gate 0.95)
  span accuracy         1.000  (gate 1.00)
  contradiction recall  1.000  (12 of 12 planted, gate 0.90)
  refusal accuracy      1.000  (gate 0.90)
  inclusion recall      1.000  (gate 0.85)
  unsupported dropped   1.000  (gate 1.00)
All gates passed.
```

Gates sit below the measured scores with a small margin, so a real
regression fails the run while harmless wording changes do not. The eval
command exits nonzero when a gate fails, and continuous integration runs
it on every change.

The demo brief, for reference: 4 sources, 16 claims (14 structured), 15
relevant claims, 6 brief sentences, 3 contradiction flags (price, battery
duration, offline maps support), and 1 stale source flagged.

## Security notes

- Local files only. The program reads the directory you point it at and
  nothing else. There is no network access anywhere in the code, and a
  `url` in source metadata is printed as a label, never fetched.
- Source text is untrusted input. It is treated as data throughout: no
  part of a source is executed, interpreted as instructions, or used to
  build file paths. Citation quotes echo source text back, so treat brief
  output with the same care as the sources themselves.
- No credentials, no configuration files, no writes. Output goes to
  standard output only.

## Observability

Every run ends with a one line report: source count, claim count,
structured claim count, relevant claims and sources, contradiction count,
stale count, dropped unsupported count, and wall time in milliseconds. The
same numbers are in the JSON output under `report`, alongside per source
freshness flags and full citation spans, so a run can be audited after the
fact without rerunning it.

## Known limits

- Claim extraction is sentence based and English shaped. Tables, footnotes,
  and claims split across sentences are not understood yet.
- Structured parsing covers common subject, verb, value shapes. A sentence
  outside those shapes still becomes a citable claim, but it cannot take
  part in contradiction detection.
- Relevance is lexical. A question that shares no vocabulary with the
  sources, beyond the small synonym table, will refuse even when a human
  would see the connection.
- Contradiction checks compare values, not units. "18 hours" against
  "1080 minutes" reads as a conflict until unit conversion lands.
- The brief is extractive, so sentences keep the voice of their sources.
  Smoother prose needs a candidate proposer behind the verification gate,
  which is the `CandidateGenerator` seam in `internal/brief`.

## Roadmap

- Unit normalization for duration, mass, distance, and currency values.
- Table row claims with cell level spans.
- A candidate proposer adapter behind the existing verification gate.
- Per attribute freshness thresholds, since prices age faster than
  headquarters.
- Export of the claim graph as JSON for inspection in other tools.

## Layout

```text
cmd/sourcebrief/     command line entry point, demo sources embedded
internal/source/     source loading, front matter, freshness
internal/claim/      claim extraction, spans, structured fields
internal/graph/      claim graph and contradiction detection
internal/brief/      ranking, assembly, verification gate, refusal
internal/eval/       labeled cases and scoring
examples/            sample sources and question
docs/                architecture note
```

## License

MIT. See [LICENSE](LICENSE).
