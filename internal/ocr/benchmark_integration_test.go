package ocr

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/storage/postgres"
)

type fakeEngine struct {
	name   string
	result Result
	err    error
	logf   func(string, ...any)
}

func (f fakeEngine) Name() string { return f.name }
func (f fakeEngine) Extract(_ context.Context, imagePath string) (Result, error) {
	if f.logf != nil {
		f.logf("fake engine %q called: imagePath=%q", f.name, imagePath)
	}
	image, err := os.ReadFile(imagePath)
	if err != nil {
		if f.logf != nil {
			f.logf("fake engine %q output: error=%v", f.name, err)
		}
		return Result{}, err
	}
	if f.logf != nil {
		f.logf("fake engine %q input read: bytes=%d", f.name, len(image))
		f.logf("fake engine %q output: format=%q rawBytes=%d text=%q error=%v", f.name, f.result.Format, len(f.result.Raw), f.result.Text, f.err)
	}
	return f.result, f.err
}

func TestBenchmarkPartialFailureAndRepublish(t *testing.T) {
	t.Log("step 1: read DATABASE_URL (value is intentionally not logged)")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATABASE_URL to an isolated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	t.Log("database connection succeeded")
	repo := postgres.New(db)
	t.Log("step 2: prepare a tiny valid PNG in a temporary input folder and a reference text file")
	inputFolder := t.TempDir()
	inputPath := filepath.Join(inputFolder, "sample.png")
	var pngBytes bytes.Buffer
	imageData := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			imageData.Set(x, y, color.White)
		}
	}
	if err := png.Encode(&pngBytes, imageData); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inputPath, pngBytes.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	referencePath := filepath.Join(t.TempDir(), "reference.txt")
	if err := os.WriteFile(referencePath, []byte("Hello World"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("test input prepared: folder=%q filename=%q pngBytes=%d referenceFile=%q", inputFolder, filepath.Base(inputPath), pngBytes.Len(), referencePath)
	t.Logf("step 3: ScanInputFolder(folder=%q, filename=%q)", inputFolder, filepath.Base(inputPath))
	acceptedPath, err := ScanInputFolder(inputFolder, filepath.Base(inputPath))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("ScanInputFolder output: acceptedPath=%q; PASS", acceptedPath)
	t.Logf("step 4: Submit(folder=%q, filename=%q, referenceFile=%q)", inputFolder, filepath.Base(inputPath), referencePath)
	runID, err := Submit(ctx, repo, inputFolder, filepath.Base(inputPath), referencePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Submit output: runID=%d error=<nil>", runID)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, runID); err != nil {
			t.Errorf("cleanup run: %v", err)
		}
	})
	t.Logf("step 5: inspect accepted benchmark and queued jobs (runID=%d)", runID)
	benchmark, err := repo.FindOCRBenchmark(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(benchmark.InputPNG, pngBytes.Bytes()) || benchmark.Reference != "Hello World" {
		t.Fatalf("accepted input mismatch: imageBytes=%d reference=%q", len(benchmark.InputPNG), benchmark.Reference)
	}
	queuedJobs, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("persisted input: name=%q bytes=%d sha256=%s reference=%q mode=%q", benchmark.InputName, len(benchmark.InputPNG), benchmark.InputSHA256, benchmark.Reference, benchmark.DatalabMode)
	for _, queued := range queuedJobs {
		t.Logf("NetForge queued job: id=%d type=%q state=%s retryLimit=%d", queued.ID, queued.Type, queued.CurrentState, queued.RetryLimit)
	}
	out := t.TempDir()
	t.Logf("step 6: Execute(runID=%d, outputFolder=%q) starts the two-worker NetForge pool", runID, out)
	engines := map[string]Engine{
		doclingJob: fakeEngine{name: "docling", result: Result{Format: "markdown", Raw: []byte("Hello World"), Text: "Hello World"}, logf: t.Logf},
		datalabJob: fakeEngine{name: "datalab", err: errors.New("provider rejected request"), logf: t.Logf},
	}
	if err := Execute(ctx, repo, runID, out, engines); err != nil {
		t.Fatal(err)
	}
	t.Log("Execute output: error=<nil>; success and failure outcomes persisted")
	terminalJobs, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, terminal := range terminalJobs {
		t.Logf("NetForge terminal job: id=%d type=%q state=%s attempts=%d latestDuration=%s failure=%q", terminal.ID, terminal.Type, terminal.CurrentState, terminal.AttemptCount, terminal.LatestAttemptDuration, terminal.FailureReason)
	}
	runDir := filepath.Join(out, fmt.Sprint(runID))
	for _, name := range []string{"docling-rapidocr.raw", "docling-rapidocr.txt", "datalab-convert.failure.json", "report.json"} {
		t.Logf("step 7: verify published artifact %q", name)
		if _, err := os.Stat(filepath.Join(runDir, name)); err != nil {
			t.Fatalf("missing %s: %v", name, err)
		}
		t.Logf("artifact %q exists; PASS", name)
	}
	t.Log("edge case: failed provider must not publish a raw result")
	if _, err := os.Stat(filepath.Join(runDir, "datalab-convert.raw")); !os.IsNotExist(err) {
		t.Fatalf("failed provider produced raw output: %v", err)
	}
	t.Log("failed provider raw artifact is absent; PASS")
	t.Logf("step 8: FindOCRReport(runID=%d)", runID)
	report, err := repo.FindOCRReport(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(report) == 0 {
		t.Fatal("empty persisted report")
	}
	t.Logf("FindOCRReport output: bytes=%d json=%s; PASS", len(report), report)
	t.Logf("step 9: FindOCRBenchmark(runID=%d)", runID)
	benchmark, err = repo.FindOCRBenchmark(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("FindOCRBenchmark output: input=%q reference=%q mode=%q", benchmark.InputName, benchmark.Reference, benchmark.DatalabMode)
	second := t.TempDir()
	t.Logf("step 10: Publish again to a new output folder %q", second)
	if err := Publish(ctx, repo, benchmark, second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(second, fmt.Sprint(runID), "report.json")); err != nil {
		t.Fatalf("republish: %v", err)
	}
	t.Log("republished persisted terminal outputs and report; PASS")
}
