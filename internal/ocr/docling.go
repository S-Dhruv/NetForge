package ocr

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Docling runs the existing local Docling CLI with RapidOCR explicitly selected.
type Docling struct {
	Binary string
}

func NewDocling(binary string) *Docling {
	if strings.TrimSpace(binary) == "" {
		binary = "docling"
	}
	return &Docling{Binary: binary}
}

func (d *Docling) Name() string { return "docling-rapidocr" }

func (d *Docling) Extract(ctx context.Context, imagePath string) (Result, error) {
	if strings.TrimSpace(imagePath) == "" {
		return Result{}, fmt.Errorf("Docling image path is empty")
	}
	if _, err := os.Stat(imagePath); err != nil {
		return Result{}, fmt.Errorf("inspect Docling input: %w", err)
	}

	outDir, err := os.MkdirTemp("", "netforge-docling-*")
	if err != nil {
		return Result{}, fmt.Errorf("create Docling output directory: %w", err)
	}
	defer os.RemoveAll(outDir)

	cmd := exec.CommandContext(ctx, d.Binary,
		imagePath,
		"--ocr-engine", "rapidocr",
		"--to", "md",
		"--output", outDir,
	)
	combinedOutput, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return Result{}, fmt.Errorf("run Docling with RapidOCR: %w", ctx.Err())
		}
		detail := strings.TrimSpace(string(combinedOutput))
		if len(detail) > 4000 {
			detail = detail[:4000] + "…[truncated]"
		}
		if detail != "" {
			return Result{}, fmt.Errorf("run Docling with RapidOCR: %w: %s", err, detail)
		}
		return Result{}, fmt.Errorf("run Docling with RapidOCR: %w", err)
	}

	markdownFiles, err := filepath.Glob(filepath.Join(outDir, "*.md"))
	if err != nil {
		return Result{}, fmt.Errorf("find Docling Markdown output: %w", err)
	}
	if len(markdownFiles) != 1 {
		return Result{}, fmt.Errorf("expected one Docling Markdown output, found %d", len(markdownFiles))
	}

	markdown, err := os.ReadFile(markdownFiles[0])
	if err != nil {
		return Result{}, fmt.Errorf("read Docling Markdown output: %w", err)
	}
	if len(strings.TrimSpace(string(markdown))) == 0 {
		return Result{}, fmt.Errorf("Docling returned empty Markdown")
	}
	return Result{Format: "markdown", Raw: markdown, Text: string(markdown)}, nil
}
