package eval

import "testing"

func TestEvalGatesPass(t *testing.T) {
	metrics := Run()
	if metrics.Cases < 20 {
		t.Errorf("cases = %d, want at least 20 labeled cases", metrics.Cases)
	}
	passed, failed := metrics.Passed()
	if !passed {
		t.Errorf("gates failed: %v (failures: %v)", failed, metrics.Failures)
	}
	if len(metrics.Failures) != 0 {
		t.Errorf("case failures: %v", metrics.Failures)
	}
}

func TestEvalMetricsAreMeasured(t *testing.T) {
	metrics := Run()
	if metrics.CitationsChecked == 0 {
		t.Error("no citations were checked")
	}
	if metrics.ContradictionsTotal == 0 {
		t.Error("no planted contradictions")
	}
	if metrics.CitationPrecision != 1 {
		t.Errorf("citation precision = %.3f", metrics.CitationPrecision)
	}
	if metrics.SpanAccuracy != 1 {
		t.Errorf("span accuracy = %.3f", metrics.SpanAccuracy)
	}
}
