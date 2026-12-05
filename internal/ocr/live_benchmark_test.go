package ocr

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/storage/postgres"
)

// TestLiveBenchmark runs the configured image through the real Docling and
// Datalab adapters. It is opt-in because it uses external services and may
// consume provider credits.
func TestLiveBenchmark(t *testing.T) {
	if os.Getenv("NETFORGE_LIVE_OCR") != "1" {
		t.Skip("set NETFORGE_LIVE_OCR=1 to run real OCR providers")
	}

	databaseURL := os.Getenv("DATABASE_URL")
	inputFolder := os.Getenv("OCR_INPUT_FOLDER")
	imageFilename := os.Getenv("OCR_IMAGE_FILENAME")
	referenceFile := os.Getenv("OCR_REFERENCE_FILE")
	outputFolder := os.Getenv("OCR_OUTPUT_FOLDER")
	for name, value := range map[string]string{
		"DATABASE_URL":       databaseURL,
		"OCR_INPUT_FOLDER":   inputFolder,
		"OCR_IMAGE_FILENAME": imageFilename,
		"OCR_REFERENCE_FILE": referenceFile,
	} {
		if value == "" {
			t.Fatalf("%s must be set for the live OCR test", name)
		}
	}
	if os.Getenv("DATALAB_API_KEY") == "" {
		t.Fatal("DATALAB_API_KEY must be set for the live OCR test")
	}
	if outputFolder == "" {
		outputFolder = t.TempDir()
	}
	t.Logf("configuration: inputFolder=%q imageFilename=%q referenceFile=%q outputFolder=%q", inputFolder, imageFilename, referenceFile, outputFolder)
	t.Log("DATABASE_URL and DATALAB_API_KEY are configured; secret values are not logged")

	acceptedPath, err := ScanInputFolder(inputFolder, imageFilename)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(acceptedPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("input selected: path=%q bytes=%d", acceptedPath, info.Size())

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("PostgreSQL connection succeeded")
	repo := postgres.New(db)

	t.Log("submitting image and reference to NetForge")
	runID, err := Submit(ctx, repo, inputFolder, imageFilename, referenceFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Submit output: runID=%d", runID)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, runID); err != nil {
			t.Errorf("cleanup live benchmark run: %v", err)
		}
	})

	jobs, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, queued := range jobs {
		t.Logf("NetForge job queued: id=%d type=%q state=%s", queued.ID, queued.Type, queued.CurrentState)
	}

	t.Log("starting NetForge workers with the real Docling and Datalab adapters")
	if err := Execute(ctx, repo, runID, outputFolder, DefaultEngines()); err != nil {
		t.Fatalf("execute OCR benchmark: %v", err)
	}
	t.Log("worker execution and publication returned without error")

	jobs, err = repo.FindByRunID(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, terminal := range jobs {
		t.Logf("NetForge job result: id=%d type=%q state=%s attempts=%d duration=%s failure=%q", terminal.ID, terminal.Type, terminal.CurrentState, terminal.AttemptCount, terminal.LatestAttemptDuration, terminal.FailureReason)
	}

	reportBytes, err := repo.FindOCRReport(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(reportBytes, &report); err != nil {
		t.Fatalf("decode persisted report: %v", err)
	}
	if len(report.Engines) != 2 {
		t.Fatalf("report has %d engine results; want 2", len(report.Engines))
	}
	t.Logf("persisted comparison report: %s", reportBytes)
	t.Logf("output directory: %s", filepath.Join(outputFolder, fmt.Sprint(runID)))
	for _, result := range report.Engines {
		if result.State != "COMPLETED" {
			t.Errorf("engine %q finished in state %s: %s", result.Engine, result.State, result.FailureReason)
		}
	}
}
