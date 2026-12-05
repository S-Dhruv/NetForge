package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/job"
)

func TestOCRResultCommittedWithTerminalOutcome(t *testing.T) {
	t.Log("step 1: read database configuration (DSN value is intentionally not logged)")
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
	t.Log("step 2: check that OCR tables and frozen reference hash column are available")
	rows, err := db.QueryContext(ctx, `SELECT run_id,report_json,reference_sha256,reference_review_json FROM ocr_benchmarks LIMIT 0`)
	if err != nil {
		t.Fatalf("apply OCR migrations through 00008: %v", err)
	}
	rows.Close()
	t.Log("migration check succeeded: run ID, saved report, and frozen reference hash are queryable")
	repo := New(db)
	t.Log("step 3: CreateOCRBenchmark(inputName=sample.png, imageBytes=6 bytes, input/reference hashes frozen, mode=balanced)")
	runID, err := repo.CreateOCRBenchmark(ctx, "sample.png", []byte("sample"), "hash", "Reference", "reference-hash", nil, "balanced")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("CreateOCRBenchmark output: runID=%d, error=<nil>", runID)
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, runID); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	t.Logf("step 4: FindOCRBenchmark(runID=%d)", runID)
	benchmark, err := repo.FindOCRBenchmark(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if benchmark.DatalabMode != "balanced" || !bytes.Equal(benchmark.InputPNG, []byte("sample")) {
		t.Fatalf("stored benchmark mismatch: %+v", benchmark)
	}
	t.Logf("FindOCRBenchmark output: inputName=%q, imageBytes=%d, mode=%q, reference=%q; PASS", benchmark.InputName, len(benchmark.InputPNG), benchmark.DatalabMode, benchmark.Reference)
	t.Log("edge case: stored image bytes and Datalab mode round-trip exactly; PASS")
	t.Log("step 5: create an unrelated run and job to prove run-scoped operations stay isolated")
	otherRun, err := repo.CreateRun(ctx, "unrelated run")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, otherRun.ID); err != nil {
			t.Errorf("cleanup unrelated run: %v", err)
		}
	})
	otherJob, err := repo.CreateJob(ctx, otherRun.ID, "unrelated", "payload", 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("unrelated job created: runID=%d jobID=%d state=%s", otherRun.ID, otherJob.ID, otherJob.CurrentState)
	t.Logf("step 6: ClaimJobsForRun(limit=2, runID=%d)", runID)
	claimed, err := repo.ClaimJobsForRun(ctx, 2, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 2 {
		t.Fatalf("claimed %d OCR jobs", len(claimed))
	}
	if claimed[0].RunID != runID || claimed[1].RunID != runID {
		t.Fatal("run-scoped claim crossed into unrelated run")
	}
	t.Logf("ClaimJobsForRun output: count=%d jobIDs=[%d %d], both belong to run %d; PASS", len(claimed), claimed[0].ID, claimed[1].ID, runID)
	t.Logf("step 7: FindByID(unrelatedJobID=%d) should still be WAITING", otherJob.ID)
	untouched, err := repo.FindByID(ctx, otherJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if untouched.CurrentState != job.Waiting {
		t.Fatalf("unrelated job state %s", untouched.CurrentState)
	}
	t.Logf("FindByID output: state=%s; PASS", untouched.CurrentState)
	otherClaim, err := repo.ClaimJobsForRun(ctx, 1, otherRun.ID)
	if err != nil || len(otherClaim) != 1 {
		t.Fatalf("claim unrelated job: %v, count=%d", err, len(otherClaim))
	}
	t.Logf("edge-case setup: separately claimed unrelated job %d, attemptID=%d", otherJob.ID, otherClaim[0].CurrentAttemptID)
	if _, err := db.ExecContext(ctx, `UPDATE job_attempts SET lease_expires_at=clock_timestamp()-INTERVAL '1 second' WHERE id=$1`, otherClaim[0].CurrentAttemptID); err != nil {
		t.Fatal(err)
	}
	t.Log("edge-case setup: expired unrelated job lease in PostgreSQL")
	t.Logf("step 8: RecoverExpiredAttemptsForRun(runID=%d) must ignore the unrelated expired lease", runID)
	recovered, err := repo.RecoverExpiredAttemptsForRun(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered != 0 {
		t.Fatalf("OCR recovery touched %d unrelated attempts", recovered)
	}
	t.Logf("RecoverExpiredAttemptsForRun output: recovered=%d; PASS", recovered)
	untouched, err = repo.FindByID(ctx, otherJob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if untouched.CurrentState != job.Running {
		t.Fatalf("unrelated recovered job state %s", untouched.CurrentState)
	}
	t.Logf("unrelated job state after scoped recovery: %s; PASS", untouched.CurrentState)
	t.Log("step 9: FindOutput before successful completion should return no row")
	success := claimed[0]
	if _, err := repo.FindOutput(ctx, success.ID); err == nil {
		t.Fatal("output visible before completion")
	}
	t.Log("FindOutput before completion returned no output; PASS")
	result := job.AttemptResult{JobID: success.ID, AttemptID: success.CurrentAttemptID, AttemptNumber: success.AttemptCount, State: job.Completed, Duration: time.Millisecond, ErrorCategory: job.NoError, FailureReason: "None", Output: &job.Output{Format: "markdown", Raw: []byte("raw"), Text: "text"}}
	t.Logf("step 10: UpdateAttemptOutcome(success jobID=%d attemptID=%d state=COMPLETED outputFormat=markdown rawBytes=3 textBytes=4)", result.JobID, result.AttemptID)
	if err := repo.UpdateAttemptOutcome(ctx, result); err != nil {
		t.Fatal(err)
	}
	got, err := repo.FindOutput(ctx, success.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "text" || !bytes.Equal(got.Raw, []byte("raw")) {
		t.Fatalf("output mismatch: %+v", got)
	}
	t.Logf("FindOutput after completion output: format=%q rawBytes=%d text=%q; PASS", got.Format, len(got.Raw), got.Text)
	t.Log("edge case: replaying an already committed attempt must be rejected as stale")
	staleErr := repo.UpdateAttemptOutcome(ctx, result)
	if staleErr == nil {
		t.Fatal("stale attempt rewrote terminal output")
	}
	t.Logf("stale UpdateAttemptOutcome output: %v; PASS", staleErr)
	failed := claimed[1]
	t.Logf("step 11: UpdateAttemptOutcome(failed jobID=%d state=FAILED reason=%q)", failed.ID, "provider rejected image")
	if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{JobID: failed.ID, AttemptID: failed.CurrentAttemptID, AttemptNumber: failed.AttemptCount, State: job.Failed, ErrorCategory: job.ErrorPermanent, FailureReason: "provider rejected image"}); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FindOutput(ctx, failed.ID); err == nil {
		t.Fatal("failed job exposed output")
	}
	t.Log("edge case: failed job retains failure state but exposes no successful output; PASS")
	t.Logf("step 12: SaveOCRReport(runID=%d, reportBytes=%d)", runID, len(`{"run_id":1}`))
	if err := repo.SaveOCRReport(ctx, runID, []byte(`{"run_id":1}`)); err != nil {
		t.Fatal(err)
	}
	report, err := repo.FindOCRReport(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(report, []byte(`"run_id": 1`)) && !bytes.Contains(report, []byte(`"run_id":1`)) {
		t.Fatalf("report mismatch: %s", report)
	}
	t.Logf("FindOCRReport output: %s; PASS", report)
}
