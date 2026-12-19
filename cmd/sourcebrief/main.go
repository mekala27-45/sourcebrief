// Command sourcebrief builds cited research briefs from local sources.
//
//	sourcebrief demo
//	sourcebrief brief --question "..." --sources DIR [--as-of YYYY-MM-DD] [--json]
//	sourcebrief eval [--json]
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/mekala27-45/sourcebrief/internal/brief"
	"github.com/mekala27-45/sourcebrief/internal/eval"
	"github.com/mekala27-45/sourcebrief/internal/source"
)

//go:embed examples/*.md
var demoSources embed.FS

const demoQuestion = "How much does the Aurora X2 cost, how long does the Aurora X2 battery last, and does the Aurora X2 support offline maps?"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	switch args[0] {
	case "demo":
		return runDemo(args[1:], stdout, stderr)
	case "brief":
		return runBrief(args[1:], stdout, stderr)
	case "eval":
		return runEval(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `sourcebrief builds cited research briefs from local source documents.

Usage:
  sourcebrief demo [--json]
  sourcebrief brief --question TEXT --sources DIR [--as-of YYYY-MM-DD]
                    [--stale-days N] [--max-sentences N]
                    [--allow-single-source] [--json]
  sourcebrief eval [--json]

Sources are .md or .txt files with title, date, and url front matter.
A file named question.txt in the sources directory is treated as the
research question, not as a source. No network access is used.
`)
}

func runDemo(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("demo", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	entries, err := demoSources.ReadDir("examples")
	if err != nil {
		fmt.Fprintln(stderr, "demo sources:", err)
		return 1
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	var docs []source.Document
	for _, name := range names {
		data, err := demoSources.ReadFile("examples/" + name)
		if err != nil {
			fmt.Fprintln(stderr, "demo sources:", err)
			return 1
		}
		docs = append(docs, source.Parse("examples/"+name, string(data)))
	}
	// A fixed reference date keeps demo output identical on every run.
	reference := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	result := brief.Build(demoQuestion, docs, brief.Options{ReferenceDate: reference})
	return printResult(result, *asJSON, stdout, stderr)
}

func runBrief(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("brief", flag.ContinueOnError)
	flags.SetOutput(stderr)
	question := flags.String("question", "", "research question")
	sourcesDir := flags.String("sources", "", "directory of source documents")
	asOf := flags.String("as-of", "", "reference date for freshness, YYYY-MM-DD")
	staleDays := flags.Int("stale-days", 365, "age in days past which a source is stale")
	maxSentences := flags.Int("max-sentences", 6, "maximum brief sentences")
	allowSingle := flags.Bool("allow-single-source", false, "allow a brief from one relevant source")
	asJSON := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if strings.TrimSpace(*question) == "" || strings.TrimSpace(*sourcesDir) == "" {
		fmt.Fprintln(stderr, "brief needs --question and --sources")
		return 2
	}
	opts := brief.Options{
		StaleDays:         *staleDays,
		MaxSentences:      *maxSentences,
		AllowSingleSource: *allowSingle,
	}
	if *asOf != "" {
		parsed, err := time.Parse("2006-01-02", *asOf)
		if err != nil {
			fmt.Fprintln(stderr, "--as-of must be YYYY-MM-DD:", err)
			return 2
		}
		opts.ReferenceDate = parsed
	}
	docs, err := source.LoadDir(*sourcesDir)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	result := brief.Build(*question, docs, opts)
	return printResult(result, *asJSON, stdout, stderr)
}

func runEval(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("eval", flag.ContinueOnError)
	flags.SetOutput(stderr)
	asJSON := flags.Bool("json", false, "print JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	metrics := eval.Run()
	passed, failed := metrics.Passed()
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(metrics); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	} else {
		fmt.Fprintf(stdout, "Evaluation over %d labeled cases\n", metrics.Cases)
		fmt.Fprintf(stdout, "  citation precision    %.3f  (%d citations checked, gate %.2f)\n",
			metrics.CitationPrecision, metrics.CitationsChecked, eval.Gates.CitationPrecision)
		fmt.Fprintf(stdout, "  span accuracy         %.3f  (gate %.2f)\n",
			metrics.SpanAccuracy, eval.Gates.SpanAccuracy)
		fmt.Fprintf(stdout, "  contradiction recall  %.3f  (%d of %d planted, gate %.2f)\n",
			metrics.ContradictionRecall, metrics.ContradictionsFound,
			metrics.ContradictionsTotal, eval.Gates.ContradictionRecall)
		fmt.Fprintf(stdout, "  refusal accuracy      %.3f  (gate %.2f)\n",
			metrics.RefusalAccuracy, eval.Gates.RefusalAccuracy)
		fmt.Fprintf(stdout, "  inclusion recall      %.3f  (gate %.2f)\n",
			metrics.InclusionRecall, eval.Gates.InclusionRecall)
		fmt.Fprintf(stdout, "  unsupported dropped   %.3f  (gate %.2f)\n",
			metrics.UnsupportedDropped, eval.Gates.UnsupportedDropped)
		for _, failure := range metrics.Failures {
			fmt.Fprintln(stdout, "  case note:", failure)
		}
	}
	if !passed {
		for _, line := range failed {
			fmt.Fprintln(stderr, "gate failed:", line)
		}
		return 1
	}
	if !*asJSON {
		fmt.Fprintln(stdout, "All gates passed.")
	}
	return 0
}

func printResult(result brief.Result, asJSON bool, stdout, stderr io.Writer) int {
	if asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(result); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	}
	fmt.Fprintf(stdout, "Question: %s\n", result.Question)
	fmt.Fprintf(stdout, "Reference date: %s\n\n", result.ReferenceDate)
	if result.Refused {
		fmt.Fprintln(stdout, "Brief refused: evidence is too thin.")
	} else {
		fmt.Fprintln(stdout, "Brief")
		for _, sentence := range result.Sentences {
			var marks []string
			for _, citation := range sentence.Citations {
				marks = append(marks, citation.SourceID)
			}
			fmt.Fprintf(stdout, "  %s [%s]\n", sentence.Text, strings.Join(marks, "]["))
		}
		fmt.Fprintln(stdout, "\nSources")
		seen := map[string]bool{}
		for _, sentence := range result.Sentences {
			for _, citation := range sentence.Citations {
				if seen[citation.ClaimID] {
					continue
				}
				seen[citation.ClaimID] = true
				label := citation.URL
				if label == "" {
					label = citation.Path
				}
				fmt.Fprintf(stdout, "  [%s] %s (%s) %s\n    claim %s, bytes %d-%d: %q\n",
					citation.SourceID, citation.Title, citation.Date, label,
					citation.ClaimID, citation.Start, citation.End, citation.Quote)
			}
		}
	}
	if len(result.Contradictions) > 0 {
		fmt.Fprintln(stdout, "\nContradictions")
		for _, con := range result.Contradictions {
			fmt.Fprintf(stdout, "  %s %s / %s: %q (%s) against %q (%s). %s. Claims: %s\n",
				con.ID, con.Subject, con.Attribute, con.ValueA, con.SourceA,
				con.ValueB, con.SourceB, con.Reason, strings.Join(con.ClaimIDs, ", "))
		}
	}
	fmt.Fprintln(stdout, "\nFreshness")
	for _, flag := range result.Freshness {
		age := "unknown age"
		if flag.AgeDays != nil {
			age = fmt.Sprintf("%d days old", *flag.AgeDays)
		}
		fmt.Fprintf(stdout, "  [%s] %s (%s): %s, %s\n",
			flag.SourceID, flag.Title, flag.Date, flag.Status, age)
	}
	if len(result.Dropped) > 0 {
		fmt.Fprintln(stdout, "\nDropped unsupported sentences")
		for _, text := range result.Dropped {
			fmt.Fprintf(stdout, "  %s\n", text)
		}
	}
	if len(result.Warnings) > 0 {
		fmt.Fprintln(stdout, "\nWarnings")
		for _, warning := range result.Warnings {
			fmt.Fprintf(stdout, "  %s\n", warning)
		}
	}
	r := result.Report
	fmt.Fprintf(stdout, "\nRun report: %d sources, %d claims (%d structured), %d relevant claims from %d sources, %d contradictions, %d stale, %d dropped, %d ms\n",
		r.Sources, r.Claims, r.Structured, r.RelevantClaims, r.RelevantSources,
		r.Contradictions, r.StaleSources, r.Dropped, r.DurationMillis)
	return 0
}
