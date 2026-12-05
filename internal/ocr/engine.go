// Package ocr contains OCR engine toolkits that share a small result contract.
package ocr

import "context"

// Result keeps the provider's raw response alongside the text used for scoring.
// Text is intentionally not normalized here; evaluation owns that decision.
type Result struct {
	Format string
	Raw    []byte
	Text   string
}

// Engine is one OCR toolkit behind the NetForge input/output boundary.
type Engine interface {
	Name() string
	Extract(ctx context.Context, imagePath string) (Result, error)
}
