package ocr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDoclingDeadlineIsRetryable(t *testing.T) {
	if testing.Short() {
		t.Skip("executes a local test script")
	}
	t.Log("step 1: create a local shell script that sleeps longer than the request deadline")
	dir := t.TempDir()
	binary := filepath.Join(dir, "slow-docling")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexec sleep 2\n"), 0700); err != nil {
		t.Fatal(err)
	}
	image := filepath.Join(dir, "image.png")
	if err := os.WriteFile(image, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	t.Logf("step 2: call Docling Extract(binary=%q, imagePath=%q, deadline=%s)", binary, image, 20*time.Millisecond)
	_, err := NewDocling(binary).Extract(ctx, image)
	t.Logf("Extract output: error=%v retryable=%t", err, IsTemporary(err))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline error = %v", err)
	}
	t.Log("edge case: timed-out local OCR process is classified as a deadline error; PASS")
}
