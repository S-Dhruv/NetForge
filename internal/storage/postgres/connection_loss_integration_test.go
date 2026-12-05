package postgres

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"netforge/internal/job"
	"netforge/internal/worker"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type closeBeforeOutcomeRepository struct {
	*Repository
	db *sql.DB
}

func (r *closeBeforeOutcomeRepository) UpdateAttemptOutcome(ctx context.Context, result job.AttemptResult) error {
	if err := r.db.Close(); err != nil {
		return err
	}
	return r.Repository.UpdateAttemptOutcome(ctx, result)
}

func TestWorkerRecoversAfterRealConnectionPoolClosures(t *testing.T) {
	t.Log("exercise application database-pool closure during a live handler and before terminal result persistence")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATABASE_URL to an isolated PostgreSQL test database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adminDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })
	if err := adminDB.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := adminDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE current_state IN ('WAITING','STALLED','RUNNING')`).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Skipf("isolated database has %d unfinished jobs", pending)
	}
	if _, err := adminDB.ExecContext(ctx, `SELECT worker_id FROM job_attempts LIMIT 0`); err != nil {
		t.Fatalf("apply migration 00007 before this test: %v", err)
	}
	adminRepo := New(adminDB)
	run, err := adminRepo.CreateRun(ctx, "connection-loss recovery integration test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminDB.ExecContext(cleanupCtx, `DELETE FROM jobs WHERE run_id=$1`, run.ID)
		_, _ = adminDB.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id=$1`, run.ID)
	})

	closeDuringHandler := func(name string) {
		t.Helper()
		created, err := adminRepo.CreateJob(ctx, run.ID, "connection-test", name, 2)
		if err != nil {
			t.Fatal(err)
		}
		workerDB, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		workerRepo := New(workerDB)
		started := make(chan *job.Job, 1)
		finished := make(chan error, 1)
		go func() {
			finished <- worker.PoolWithResult(ctx, 1, func(handlerCtx context.Context, current *job.Job) (*job.Output, error) {
				started <- current
				<-handlerCtx.Done()
				return nil, handlerCtx.Err()
			}, workerRepo, 30*time.Second)
		}()
		var claimed *job.Job
		select {
		case claimed = <-started:
		case <-ctx.Done():
			t.Fatalf("handler never started: %v", ctx.Err())
		}
		t.Logf("closing the actual worker database pool during job=%d attempt=%d worker=%s", claimed.ID, claimed.AttemptCount, "recorded in PostgreSQL")
		if err := workerDB.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-finished:
			if err == nil {
				t.Fatal("worker pool returned nil after its DB pool closed")
			}
			t.Logf("worker stopped after connection loss: %v", err)
		case <-ctx.Done():
			t.Fatalf("worker did not stop after connection loss: %v", ctx.Err())
		}
		waitForAttemptLease(t, ctx, adminRepo, created.ID)
		count, err := adminRepo.RecoverExpiredAttempts(ctx)
		if err != nil || count != 1 {
			t.Fatalf("recover expired attempt count=%d err=%v", count, err)
		}
		returnDueRetry(t, ctx, adminRepo, created.ID)
		if err := worker.PoolFunction(ctx, 1, func(context.Context, *job.Job) error { return nil }, adminRepo, 5*time.Second); err != nil {
			t.Fatal(err)
		}
		jobRow, err := adminRepo.FindByID(ctx, created.ID)
		if err != nil || jobRow.CurrentState != job.Completed {
			t.Fatalf("recovered job state=%v err=%v; want COMPLETED", jobRow.CurrentState, err)
		}
		history, err := adminRepo.FindAttemptsByJobID(ctx, created.ID)
		if err != nil || len(history) != 2 || history[0].Outcome != job.AttemptAbandoned || history[0].WorkerID == "" || history[1].Outcome != job.AttemptOutcome(job.Completed) || history[1].WorkerID == "" {
			t.Fatalf("recovery history=%#v err=%v; want abandoned first worker then completed replacement attempt", history, err)
		}
		t.Logf("job %d recovered: attempt 1 worker=%s ABANDONED; attempt 2 worker=%s COMPLETED", created.ID, history[0].WorkerID, history[1].WorkerID)
	}

	closeDuringHandler("connection-closed-during-handler")

	t.Log("close the application pool exactly as the completed handler is about to persist its output")
	created, err := adminRepo.CreateJob(ctx, run.ID, "connection-test", "connection-closed-before-outcome", 2)
	if err != nil {
		t.Fatal(err)
	}
	workerDB, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	wrapped := &closeBeforeOutcomeRepository{Repository: New(workerDB), db: workerDB}
	poolErr := worker.PoolFunction(ctx, 1, func(context.Context, *job.Job) error { return nil }, wrapped, 5*time.Second)
	if poolErr == nil {
		t.Fatalf("worker pool error after close-before-outcome = %v; want connection closure error", poolErr)
	}
	t.Logf("outcome persistence failed on the closed pool as expected: %v", poolErr)
	waitForAttemptLease(t, ctx, adminRepo, created.ID)
	if recovered, err := adminRepo.RecoverExpiredAttempts(ctx); err != nil || recovered != 1 {
		t.Fatalf("recover result-write attempt=%d err=%v", recovered, err)
	}
	returnDueRetry(t, ctx, adminRepo, created.ID)
	if err := worker.PoolFunction(ctx, 1, func(context.Context, *job.Job) error { return nil }, adminRepo, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	jobRow, err := adminRepo.FindByID(ctx, created.ID)
	if err != nil || jobRow.CurrentState != job.Completed {
		t.Fatalf("result-write recovery state=%v err=%v", jobRow.CurrentState, err)
	}
	history, err := adminRepo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 2 || history[0].Outcome != job.AttemptAbandoned || history[1].Outcome != job.AttemptOutcome(job.Completed) {
		t.Fatalf("result-write recovery attempts=%#v err=%v", history, err)
	}
	t.Logf("job %d was recovered and completed on attempt 2; the first result did not commit", created.ID)
}

func waitForAttemptLease(t *testing.T, ctx context.Context, repo *Repository, jobID int64) {
	t.Helper()
	history, err := repo.FindAttemptsByJobID(ctx, jobID)
	if err != nil || len(history) == 0 {
		t.Fatalf("read lease history=%#v err=%v", history, err)
	}
	delay := time.Until(history[len(history)-1].LeaseExpiresAt) + 100*time.Millisecond
	if delay > 0 {
		t.Logf("waiting %s for the real PostgreSQL lease to expire", delay.Round(time.Millisecond))
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}

func returnDueRetry(t *testing.T, ctx context.Context, repo *Repository, jobID int64) {
	t.Helper()
	row, err := repo.FindByID(ctx, jobID)
	if err != nil {
		t.Fatal(err)
	}
	if row.RetryAt == nil {
		return
	}
	delay := time.Until(*row.RetryAt)
	if delay > 0 {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
}
