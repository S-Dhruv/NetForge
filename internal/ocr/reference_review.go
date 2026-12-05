package ocr

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ReferenceReview is a separate human sign-off bound to exact reference bytes.
// Store it beside the reference as <reference-path>.review.json.
type ReferenceReview struct {
	ReferenceSHA256        string    `json:"reference_sha256"`
	ReviewedBy             string    `json:"reviewed_by"`
	ReviewedAt             time.Time `json:"reviewed_at"`
	SourcePages            int       `json:"source_pages"`
	PagesReviewed          int       `json:"pages_reviewed"`
	TranscriptionConfirmed bool      `json:"transcription_confirmed"`
	PageCoverageConfirmed  bool      `json:"page_coverage_confirmed"`
}

func readReferenceReview(referencePath string, reference []byte) ([]byte, bool, error) {
	if strings.TrimSpace(referencePath) == "" {
		return nil, false, nil
	}
	data, err := os.ReadFile(referencePath + ".review.json")
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read reference review sidecar: %w", err)
	}
	var review ReferenceReview
	if err := json.Unmarshal(data, &review); err != nil {
		return nil, false, fmt.Errorf("decode reference review sidecar: %w", err)
	}
	hash := sha256.Sum256(reference)
	valid := review.ReferenceSHA256 == hex.EncodeToString(hash[:]) &&
		strings.TrimSpace(review.ReviewedBy) != "" && !review.ReviewedAt.IsZero() &&
		review.SourcePages > 0 && review.PagesReviewed == review.SourcePages &&
		review.TranscriptionConfirmed && review.PageCoverageConfirmed
	if ext := strings.ToLower(filepath.Ext(referencePath)); ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
		valid = valid && review.SourcePages == 1
	}
	return data, valid, nil
}

// ReferenceReviewApproved reports whether a matching second-review sidecar
// confirms transcription and complete page coverage for these exact bytes.
func ReferenceReviewApproved(referencePath string, reference []byte) (bool, error) {
	_, approved, err := readReferenceReview(referencePath, reference)
	return approved, err
}
