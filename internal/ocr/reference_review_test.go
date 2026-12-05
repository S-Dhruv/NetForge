package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReferenceReviewRequiresMatchingHashAndCompletePages(t *testing.T) {
	dir := t.TempDir()
	refPath := filepath.Join(dir, "page.png")
	reference := []byte("Visible page transcription")
	if err := os.WriteFile(refPath, []byte("synthetic image bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(reference)
	review := ReferenceReview{
		ReferenceSHA256: hex.EncodeToString(hash[:]), ReviewedBy: "reviewer-2",
		ReviewedAt:  time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC),
		SourcePages: 1, PagesReviewed: 1, TranscriptionConfirmed: true, PageCoverageConfirmed: true,
	}
	writeReview := func() {
		t.Helper()
		data, err := json.Marshal(review)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(refPath+".review.json", data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	writeReview()
	approved, err := ReferenceReviewApproved(refPath, reference)
	if err != nil || !approved {
		t.Fatalf("matching second review approval=(%t, %v), want (true, nil)", approved, err)
	}

	approved, err = ReferenceReviewApproved(refPath, []byte("edited reference"))
	if err != nil || approved {
		t.Fatalf("changed reference approval=(%t, %v), want (false, nil)", approved, err)
	}

	review.PagesReviewed = 0
	writeReview()
	approved, err = ReferenceReviewApproved(refPath, reference)
	if err != nil || approved {
		t.Fatalf("incomplete page review approval=(%t, %v), want (false, nil)", approved, err)
	}
}
