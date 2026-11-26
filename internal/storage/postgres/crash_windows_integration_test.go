package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/job"
	"netforge/internal/worker"
)

type recoverBeforeOutcomeStore struct {
	*Repository
	beforeOutcome func(context.Context, job.AttemptResult) error
}

func (s *recoverBeforeOutcomeStore) UpdateAttemptOutcome(ctx context.Context, result job.AttemptResult) error {
	if err := s.beforeOutcome(ctx, result); err != nil {
		return err
	}
	return s.Repository.UpdateAttemptOutcome(ctx, result)
}

func TestRepository_RecoversCrashWindows(t *testing.T) {
	t.Log("step 1: connect to an isolated PostgreSQL test database")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATABASE_URL to an isolated PostgreSQL test database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("connect to test database: %v", err)
	}
	var pending int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE current_state IN ('WAITING', 'STALLED', 'RUNNING')`).Scan(&pending); err != nil {
		t.Fatalf("check for unfinished jobs: %v", err)
	}
	if pending != 0 {
		t.Skipf("test database has %d unfinished jobs; use an isolated empty database", pending)
	}
	if _, err := db.ExecContext(ctx, `SELECT lease_expires_at, last_heartbeat_at, recovered_at FROM job_attempts LIMIT 0`); err != nil {
		t.Fatalf("attempt lease migrations are missing: %v", err)
	}

	repo := New(db)
	run, err := repo.CreateRun(ctx, "crash-window integration test")
	if err != nil {
		t.Fatalf("create test run: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM jobs WHERE run_id = $1`, run.ID); err != nil {
			t.Errorf("delete test jobs: %v", err)
		}
		if _, err := db.ExecContext(cleanupCtx, `DELETE FROM runs WHERE id = $1`, run.ID); err != nil {
			t.Errorf("delete test run: %v", err)
		}
	})

	expireLease := func(ctx context.Context, attemptID int64) error {
		_, err := db.ExecContext(ctx, `UPDATE job_attempts SET lease_expires_at = clock_timestamp() - INTERVAL '1 second' WHERE id = $1`, attemptID)
		return err
	}

	t.Log("step 2: claim a zero-retry job, then simulate a crash before the handler starts")
	afterClaim, err := repo.CreateJob(ctx, run.ID, "crash-after-claim", "before-handler", 0)
	if err != nil {
		t.Fatalf("create after-claim job: %v", err)
	}
	afterClaimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(afterClaimed) != 1 || afterClaimed[0].ID != afterClaim.ID {
		t.Fatalf("claim after-claim job = %#v, error %v; want job %d", afterClaimed, err, afterClaim.ID)
	}
	if err := expireLease(ctx, afterClaimed[0].CurrentAttemptID); err != nil {
		t.Fatalf("expire claim lease: %v", err)
	}
	recovered, err := repo.RecoverExpiredAttempts(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("recover after-claim crash = %d attempts, error %v; want 1", recovered, err)
	}
	afterClaimState, err := repo.FindByID(ctx, afterClaim.ID)
	if err != nil {
		t.Fatalf("read after-claim job: %v", err)
	}
	afterClaimHistory, err := repo.FindAttemptsByJobID(ctx, afterClaim.ID)
	if err != nil || len(afterClaimHistory) != 1 {
		t.Fatalf("after-claim history = %d, error %v; want 1", len(afterClaimHistory), err)
	}
	afterClaimMatches := afterClaimState.CurrentState == job.Failed &&
		afterClaimHistory[0].Outcome == job.AttemptAbandoned && afterClaimHistory[0].RecoveredAt != nil &&
		afterClaimHistory[0].EndedAt == nil && !afterClaimHistory[0].DurationKnown
	t.Logf("step 3: after-claim job=%s attempt=%s recovered=%v ended=%v duration-known=%t; expected FAILED/ABANDONED with no end or duration; matches=%t", afterClaimState.CurrentState, afterClaimHistory[0].Outcome, afterClaimHistory[0].RecoveredAt, afterClaimHistory[0].EndedAt, afterClaimHistory[0].DurationKnown, afterClaimMatches)
	if !afterClaimMatches {
		t.Errorf("after-claim recovery mismatch: job=%#v attempt=%#v", afterClaimState, afterClaimHistory[0])
	}

	t.Log("step 4: start a handler, recover its expired lease while it is running, and verify the worker cancels it")
	duringHandler, err := repo.CreateJob(ctx, run.ID, "crash-during-handler", "running-handler", 2)
	if err != nil {
		t.Fatalf("create during-handler job: %v", err)
	}
	duringClaimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(duringClaimed) != 1 || duringClaimed[0].ID != duringHandler.ID {
		t.Fatalf("claim during-handler job = %#v, error %v; want job %d", duringClaimed, err, duringHandler.ID)
	}
	jobs := make(chan *job.Job, 1)
	jobs <- duringClaimed[0]
	close(jobs)
	handlerStarted := make(chan struct{}, 1)
	handlerStopped := make(chan struct{}, 1)
	workerResult := make(chan error, 1)
	go func() {
		workerResult <- worker.RunWorkers(ctx, 1, jobs, func(handlerCtx context.Context, _ *job.Job) error {
			handlerStarted <- struct{}{}
			<-handlerCtx.Done()
			handlerStopped <- struct{}{}
			return nil
		}, repo, nil, 10*time.Second)
	}()
	select {
	case <-handlerStarted:
		t.Log("step 5: handler started and is waiting for cancellation")
	case <-ctx.Done():
		t.Fatalf("handler did not start before test context ended: %v", ctx.Err())
	}
	if err := expireLease(ctx, duringClaimed[0].CurrentAttemptID); err != nil {
		t.Fatalf("expire during-handler lease: %v", err)
	}
	recovered, err = repo.RecoverExpiredAttempts(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("recover during-handler lease = %d attempts, error %v; want 1", recovered, err)
	}
	t.Log("step 6: recovery replaced the live claim; wait for the worker heartbeat to detect lost ownership")
	select {
	case <-handlerStopped:
		t.Log("step 7: handler exited after worker canceled its context")
	case <-ctx.Done():
		t.Fatalf("handler was not canceled after lease recovery: %v", ctx.Err())
	}
	select {
	case err := <-workerResult:
		if err != nil {
			t.Fatalf("worker returned error after discarding stale result: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("worker did not finish after handler cancellation: %v", ctx.Err())
	}
	duringState, err := repo.FindByID(ctx, duringHandler.ID)
	if err != nil {
		t.Fatalf("read during-handler job: %v", err)
	}
	duringHistory, err := repo.FindAttemptsByJobID(ctx, duringHandler.ID)
	if err != nil || len(duringHistory) != 1 {
		t.Fatalf("during-handler history = %d, error %v; want 1", len(duringHistory), err)
	}
	duringMatches := duringState.CurrentState == job.Stalled && duringHistory[0].Outcome == job.AttemptAbandoned && duringHistory[0].EndedAt == nil
	t.Logf("step 8: during-handler job=%s attempt=%s ended=%v; expected STALLED/ABANDONED and stale result discarded; matches=%t", duringState.CurrentState, duringHistory[0].Outcome, duringHistory[0].EndedAt, duringMatches)
	if !duringMatches {
		t.Errorf("during-handler recovery mismatch: job=%#v attempt=%#v", duringState, duringHistory[0])
	}
	if err := repo.UpdateState(ctx, duringHandler.ID, job.Failed); err != nil {
		t.Fatalf("mark verified during-handler fixture terminal: %v", err)
	}
	t.Log("step 8a: marked the verified fixture terminal so its scheduled retry cannot interfere with the next case")

	t.Log("step 9: let a handler finish, recover its lease immediately before outcome persistence, and reject its result")
	beforePersistence, err := repo.CreateJob(ctx, run.ID, "crash-before-outcome", "completed-handler", 0)
	if err != nil {
		t.Fatalf("create before-outcome job: %v", err)
	}
	beforeClaimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(beforeClaimed) != 1 || beforeClaimed[0].ID != beforePersistence.ID {
		t.Fatalf("claim before-outcome job = %#v, error %v; want job %d", beforeClaimed, err, beforePersistence.ID)
	}
	staleStore := &recoverBeforeOutcomeStore{
		Repository: repo,
		beforeOutcome: func(outcomeCtx context.Context, result job.AttemptResult) error {
			if err := expireLease(outcomeCtx, result.AttemptID); err != nil {
				return err
			}
			recovered, err := repo.RecoverExpiredAttempts(outcomeCtx)
			if err != nil {
				return err
			}
			if recovered != 1 {
				return fmt.Errorf("recovered %d attempts before outcome write, want 1", recovered)
			}
			return nil
		},
	}
	jobs = make(chan *job.Job, 1)
	jobs <- beforeClaimed[0]
	close(jobs)
	workerErr := worker.RunWorkers(ctx, 1, jobs, func(context.Context, *job.Job) error {
		t.Log("step 10: handler finished successfully; store hook recovers lease before the result write")
		return nil
	}, staleStore, nil, 10*time.Second)
	staleResultRejected := workerErr != nil && strings.Contains(workerErr.Error(), "no longer current")
	t.Logf("step 11: outcome persistence error=%v; expected stale-owner rejection; matches=%t", workerErr, staleResultRejected)
	if !staleResultRejected {
		t.Errorf("stale completed result was not rejected as expected: %v", workerErr)
	}
	beforeState, err := repo.FindByID(ctx, beforePersistence.ID)
	if err != nil {
		t.Fatalf("read before-outcome job: %v", err)
	}
	beforeHistory, err := repo.FindAttemptsByJobID(ctx, beforePersistence.ID)
	if err != nil || len(beforeHistory) != 1 {
		t.Fatalf("before-outcome history = %d, error %v; want 1", len(beforeHistory), err)
	}
	beforeMatches := beforeState.CurrentState == job.Failed && beforeHistory[0].Outcome == job.AttemptAbandoned && beforeHistory[0].EndedAt == nil
	t.Logf("step 12: before-outcome job=%s attempt=%s ended=%v; expected FAILED/ABANDONED with no normal end; matches=%t", beforeState.CurrentState, beforeHistory[0].Outcome, beforeHistory[0].EndedAt, beforeMatches)
	if !beforeMatches {
		t.Errorf("before-outcome recovery mismatch: job=%#v attempt=%#v", beforeState, beforeHistory[0])
	}
}
