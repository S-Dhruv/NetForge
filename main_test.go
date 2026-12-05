package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/storage/postgres"
)

func TestBatchSubmissionResumeUsesReservedRun(t *testing.T) {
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
	repo := postgres.New(db)
	runID := time.Now().UTC().UnixNano()
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, runID); err != nil {
			t.Errorf("clean up reserved run: %v", err)
		}
	})
	input := filepath.Join("testdata", "demo", "demo_receipt.png")
	manifestPath := filepath.Join(t.TempDir(), "batch.resume.json")
	reserved := batchManifest{
		OutputBase: filepath.Join(t.TempDir(), "batch"),
		Pending:    []pendingBatchInput{{Path: input, RunID: runID}},
	}
	if err := writeBatchManifest(manifestPath, reserved); err != nil {
		t.Fatal(err)
	}
	first := reserved
	if err := submitPendingBatchInputs(ctx, repo, &first, manifestPath); err != nil {
		t.Fatal(err)
	}
	if len(first.Report.Items) != 1 || first.Report.Items[0].RunID != runID {
		t.Fatalf("first submission did not record run %d: %+v", runID, first.Report.Items)
	}
	// Restore the reserved-only manifest to represent a crash after DB commit
	// and before the completed item was published to the manifest.
	if err := writeBatchManifest(manifestPath, reserved); err != nil {
		t.Fatal(err)
	}
	resumed := reserved
	if err := submitPendingBatchInputs(ctx, repo, &resumed, manifestPath); err != nil {
		t.Fatal(err)
	}
	if len(resumed.Report.Items) != 1 || resumed.Report.Items[0].RunID != runID {
		t.Fatalf("resume did not reuse run %d: %+v", runID, resumed.Report.Items)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE id=$1`, runID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("got %d persisted runs for reserved ID %d", count, runID)
	}
}
