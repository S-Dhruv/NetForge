package ocr

import (
	"math"
	"strings"
	"testing"
)

func TestScoreVisibleMarkdownAndHiddenTarget(t *testing.T) {
	reference := "# Field Operations Report\n\nContact: [audit+april@example.org](mailto:audit+april@example.org)\n\nVisible URL: [https://docs.example.org/ops/OPS-2604](https://docs.example.org/ops/OPS-2604)"
	output := "Field Operations Report Contact: audit+april@example.org Visible URL: https://docs.example.org/ops/OPS-2604"
	t.Logf("step 1: Score(reference=%q, output=%q)", reference, output)
	cer, wer, err := Score(reference, output)
	if err != nil {
		t.Fatal(err)
	}
	if cer != 0 || wer != 0 {
		t.Fatalf("matching visible text scored CER=%v WER=%v", cer, wer)
	}
	t.Logf("Score output for matching visible text: CER=%g WER=%g; hidden Markdown link target excluded; PASS", cer, wer)

	wrong := "Field Operations Report Contact: wrong@example.org Visible URL: https://docs.example.org/ops/OPS-2604"
	t.Logf("step 2: Score with one incorrect email: output=%q", wrong)
	cer, wer, err = Score(reference, wrong)
	if err != nil {
		t.Fatal(err)
	}
	if !(cer > 0 && wer > 0) || math.IsNaN(cer) || math.IsNaN(wer) {
		t.Fatalf("mismatch scored CER=%v WER=%v", cer, wer)
	}
	t.Logf("Score output for mismatch: CER=%g WER=%g; both detect the incorrect email; PASS", cer, wer)
}

func TestScoreRejectsEmptyAndHugeReference(t *testing.T) {
	t.Log("step 1: Score rejects a reference that normalizes to empty visible text")
	if _, _, err := Score(" \n", "text"); err == nil {
		t.Fatal("expected empty reference error")
	} else {
		t.Logf("empty reference output: error=%v; PASS", err)
	}
	t.Log("step 2: Score rejects visible text larger than the 20,000-character limit")
	if _, _, err := Score(strings.Repeat("x", 20001), "x"); err == nil {
		t.Fatal("expected size error")
	} else {
		t.Logf("oversized reference output: error=%v; PASS", err)
	}
}
