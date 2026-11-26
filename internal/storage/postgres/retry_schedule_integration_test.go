package postgres

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/job"
)

func TestRepository_ClaimJobsWaitsUntilRetryAt(t *testing.T) {
	t.Log("step 1: connect to an isolated PostgreSQL database and verify the retry/attempt migrations")
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("set DATABASE_URL to an isolated PostgreSQL test database")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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
	if err := db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM jobs
		WHERE current_state IN ('WAITING', 'STALLED', 'RUNNING')
	`).Scan(&pending); err != nil {
		t.Fatalf("check for pending jobs: %v", err)
	}
	if pending != 0 {
		t.Skipf("test database has %d unfinished jobs; use an isolated database with no pending jobs", pending)
	}
	rows, err := db.QueryContext(ctx, `SELECT retry_at FROM jobs LIMIT 0`)
	if err != nil {
		t.Fatalf("retry_at column unavailable; apply migration 00003 first: %v", err)
	}
	rows.Close()
	rows, err = db.QueryContext(ctx, `SELECT lease_expires_at, last_heartbeat_at, recovered_at FROM job_attempts LIMIT 0`)
	if err != nil {
		t.Fatalf("attempt lease columns unavailable; apply migration 00005 after 00004: %v", err)
	}
	rows.Close()

	repo := New(db)
	run, err := repo.CreateRun(ctx, "retry scheduling integration test")
	if err != nil {
		t.Fatalf("create test run: %v", err)
	}
	t.Logf("step 2: created run id=%d", run.ID)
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

	created, err := repo.CreateJob(ctx, run.ID, "retry-test", "payload", 2)
	if err != nil {
		t.Fatalf("create test job: %v", err)
	}
	t.Logf("step 3: created job id=%d state=%s retry-limit=%d", created.ID, created.CurrentState, created.RetryLimit)
	byRun, err := repo.FindByRunID(ctx, run.ID)
	if err != nil || len(byRun) != 1 || byRun[0].ID != created.ID {
		t.Fatalf("FindByRunID returned %d jobs, error %v; want created job %d", len(byRun), err, created.ID)
	}
	t.Logf("step 4: FindByRunID returned job id=%d state=%s; matches=true", byRun[0].ID, byRun[0].CurrentState)

	storedRun, err := repo.FindRunByID(ctx, run.ID)
	if err != nil {
		t.Fatalf("FindRunByID: %v", err)
	}
	t.Logf("step 5: FindRunByID returned id=%d query=%q status=%s", storedRun.ID, storedRun.Query, storedRun.Status)
	if storedRun.ID != run.ID || storedRun.Query != run.Query {
		t.Errorf("FindRunByID mismatch: got id=%d query=%q, want id=%d query=%q", storedRun.ID, storedRun.Query, run.ID, run.Query)
	}
	if storedRun.Status != job.Waiting {
		t.Errorf("FindRunByID status mismatch: got %q, want %q", storedRun.Status, job.Waiting)
	}
	if err := repo.UpdateRunStatus(ctx, run.ID, job.Running); err != nil {
		t.Fatalf("UpdateRunStatus: %v", err)
	}
	storedRun, err = repo.FindRunByID(ctx, run.ID)
	if err != nil {
		t.Fatalf("FindRunByID after UpdateRunStatus: %v", err)
	}
	runStatusMatches := storedRun.Status == job.Running
	t.Logf("step 6: UpdateRunStatus(RUNNING), readback status=%s; matches=%t", storedRun.Status, runStatusMatches)
	if !runStatusMatches {
		t.Errorf("run status readback mismatch: got %q, want %q", storedRun.Status, job.Running)
	}
	t.Log("step 6a: empty the stored run status to verify FindRunByID keeps its WAITING default")
	if _, err := db.ExecContext(ctx, `UPDATE runs SET status = '' WHERE id = $1`, run.ID); err != nil {
		t.Fatalf("empty run status for fallback check: %v", err)
	}
	storedRun, err = repo.FindRunByID(ctx, run.ID)
	if err != nil {
		t.Fatalf("FindRunByID with empty status: %v", err)
	}
	fallbackMatches := storedRun.Status == job.Waiting
	t.Logf("step 6b: empty stored status returned as %s; expected WAITING; matches=%t", storedRun.Status, fallbackMatches)
	if !fallbackMatches {
		t.Errorf("empty run status fallback = %q, want %q", storedRun.Status, job.Waiting)
	}

	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("claim initial attempt: %v", err)
	}
	if len(claimed) != 1 || claimed[0].ID != created.ID {
		t.Fatalf("initial claim = %#v, want test job %d", claimed, created.ID)
	}
	t.Logf("step 7: ClaimJobs returned job=%d state=%s attempt=%d", claimed[0].ID, claimed[0].CurrentState, claimed[0].AttemptCount)

	retryAt := time.Now().UTC().Add(100 * time.Millisecond).Truncate(time.Microsecond)
	if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{
		JobID: created.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: job.Stalled, Duration: 5 * time.Millisecond, RetryAt: &retryAt,
		ErrorCategory: job.ErrorTemporary, FailureReason: "network timeout",
	}); err != nil {
		t.Fatalf("save scheduled retry: %v", err)
	}
	t.Log("step 8: UpdateAttemptOutcome saved STALLED state, duration, retry time, category, and reason")
	stored, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("read scheduled retry: %v", err)
	}
	if stored.RetryAt == nil || !stored.RetryAt.Equal(retryAt) {
		t.Fatalf("persisted retry time = %v, want %v", stored.RetryAt, retryAt)
	}
	t.Logf("step 9: FindByID state=%s duration=%s retryAt=%v reason=%q", stored.CurrentState, stored.LatestAttemptDuration, stored.RetryAt, stored.FailureReason)
	nextRetryAt, err := repo.NextRetryAt(ctx)
	if err != nil {
		t.Fatalf("find next retry time: %v", err)
	}
	if nextRetryAt == nil || !nextRetryAt.Equal(retryAt) {
		t.Fatalf("next retry time = %v, want %v", nextRetryAt, retryAt)
	}
	t.Logf("step 10: NextRetryAt returned %v; matches persisted retryAt=%t", nextRetryAt, nextRetryAt.Equal(retryAt))

	tooEarly, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("claim before retry time: %v", err)
	}
	if len(tooEarly) != 0 {
		t.Fatalf("claimed %d jobs before retry time, want none", len(tooEarly))
	}

	wait := time.Until(retryAt)
	if wait > 0 {
		timer := time.NewTimer(wait + 10*time.Millisecond)
		select {
		case <-ctx.Done():
			t.Fatalf("wait for retry time: %v", ctx.Err())
		case <-timer.C:
		}
	}

	due, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("claim due retry: %v", err)
	}
	if len(due) != 1 || due[0].ID != created.ID {
		t.Fatalf("claim after retry time = %#v, want test job %d", due, created.ID)
	}
	if due[0].AttemptCount != 2 {
		t.Errorf("attempt count = %d, want 2", due[0].AttemptCount)
	}
	stored, err = repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("read claimed retry: %v", err)
	}
	if stored.RetryAt != nil {
		t.Errorf("retry time after claim = %v, want nil", stored.RetryAt)
	}
	history, err := repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("read attempts before renewal = %d records, error %v", len(history), err)
	}
	if history[0].Outcome != job.AttemptOutcome(job.Stalled) || history[0].EndedAt == nil ||
		!history[0].DurationKnown || history[0].Duration != 5*time.Millisecond ||
		history[0].ErrorCategory != job.ErrorTemporary || history[0].FailureReason != "network timeout" {
		t.Fatalf("normal attempt outcome was not persisted with its failure context: %#v", history[0])
	}
	t.Logf("step 11: FindAttemptsByJobID normal result outcome=%s ended=%v duration=%s known=%t category=%s reason=%q", history[0].Outcome, history[0].EndedAt, history[0].Duration, history[0].DurationKnown, history[0].ErrorCategory, history[0].FailureReason)
	if history[1].Outcome != job.AttemptInProgress || history[1].StartedAt.IsZero() ||
		!history[1].LastHeartbeatAt.Equal(history[1].StartedAt) ||
		!history[1].LeaseExpiresAt.After(history[1].StartedAt) {
		t.Fatalf("claim did not create lease-backed attempt start: %#v", history[1])
	}
	oldLeaseExpiry := history[1].LeaseExpiresAt
	oldHeartbeat := history[1].LastHeartbeatAt
	owned, err := repo.RenewLease(ctx, created.ID, due[0].CurrentAttemptID, due[0].AttemptCount, job.LeaseDuration)
	if err != nil || !owned {
		t.Fatalf("renew attempt lease = %v, error %v; want owned", owned, err)
	}
	history, err = repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 2 {
		t.Fatalf("read attempts after renewal = %d records, error %v", len(history), err)
	}
	if history[1].LastHeartbeatAt.Before(oldHeartbeat) || !history[1].LeaseExpiresAt.After(oldLeaseExpiry) {
		t.Fatalf("lease renewal did not advance heartbeat/expiry: %#v", history[1])
	}
	t.Logf("step 12: RenewLease updated heartbeat %s -> %s and expiry %s -> %s", oldHeartbeat, history[1].LastHeartbeatAt, oldLeaseExpiry, history[1].LeaseExpiresAt)
	nextLeaseWake, err := repo.NextRetryAt(ctx)
	if err != nil {
		t.Fatalf("NextRetryAt with active attempt: %v", err)
	}
	if nextLeaseWake == nil || !nextLeaseWake.Equal(history[1].LeaseExpiresAt) {
		t.Fatalf("NextRetryAt with active attempt = %v, want lease expiry %v", nextLeaseWake, history[1].LeaseExpiresAt)
	}
	t.Logf("step 13: NextRetryAt returned active lease expiry %v; matches=true", nextLeaseWake)

	if _, err := db.ExecContext(ctx, `UPDATE job_attempts SET lease_expires_at = clock_timestamp() - INTERVAL '1 second' WHERE id = $1`, due[0].CurrentAttemptID); err != nil {
		t.Fatalf("expire second attempt lease: %v", err)
	}
	type recoveryResult struct {
		count int
		err   error
	}
	recoveryResults := make(chan recoveryResult, 2)
	for range 2 {
		go func() {
			count, err := repo.RecoverExpiredAttempts(ctx)
			recoveryResults <- recoveryResult{count: count, err: err}
		}()
	}
	recovered := 0
	for range 2 {
		result := <-recoveryResults
		if result.err != nil {
			t.Fatalf("recover expired attempt: %v", result.err)
		}
		recovered += result.count
	}
	if recovered != 1 {
		t.Fatalf("concurrent recovery count = %d, want exactly 1 recovered attempt", recovered)
	}
	t.Logf("step 14: two concurrent RecoverExpiredAttempts calls recovered %d attempt total; want exactly 1", recovered)
	stored, err = repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("read recovered job: %v", err)
	}
	if stored.CurrentState != job.Stalled || stored.RetryAt == nil || stored.ConsecutiveAbandonedAttempts != 1 {
		t.Errorf("recovered job = state %s, retry %v, abandonment count %d", stored.CurrentState, stored.RetryAt, stored.ConsecutiveAbandonedAttempts)
	}
	history, err = repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil {
		t.Fatalf("read attempt history: %v", err)
	}
	if len(history) != 2 || history[1].Outcome != job.AttemptAbandoned || history[1].RecoveredAt == nil ||
		history[1].EndedAt != nil || history[1].DurationKnown || history[1].LastHeartbeatAt.IsZero() {
		t.Fatalf("unexpected recovered attempt history: %#v", history)
	}
	t.Logf("step 15: expired attempt outcome=%s recovered=%v ended=%v duration-known=%t last-heartbeat=%s", history[1].Outcome, history[1].RecoveredAt, history[1].EndedAt, history[1].DurationKnown, history[1].LastHeartbeatAt)
	if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{
		JobID: created.ID, AttemptID: due[0].CurrentAttemptID, AttemptNumber: due[0].AttemptCount,
		State: job.Completed, ErrorCategory: job.NoError, FailureReason: "None",
	}); err == nil {
		t.Fatal("stale owner outcome succeeded after recovery")
	}
	t.Log("step 16: stale owner outcome was rejected; matches=true")

	t.Log("step 17: create a zero-retry job and let its lease expire without renewal")
	failing, err := repo.CreateJob(ctx, run.ID, "recovery-failure-test", "no-retries", 0)
	if err != nil {
		t.Fatalf("create zero-retry job: %v", err)
	}
	failingClaim, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(failingClaim) != 1 || failingClaim[0].ID != failing.ID {
		t.Fatalf("claim zero-retry job = %#v, error %v; want job %d", failingClaim, err, failing.ID)
	}
	var heartbeatBefore time.Time
	if err := db.QueryRowContext(ctx, `SELECT last_heartbeat_at FROM job_attempts WHERE id = $1`, failingClaim[0].CurrentAttemptID).Scan(&heartbeatBefore); err != nil {
		t.Fatalf("read initial heartbeat: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE job_attempts SET lease_expires_at = clock_timestamp() - INTERVAL '1 second' WHERE id = $1`, failingClaim[0].CurrentAttemptID); err != nil {
		t.Fatalf("expire unrenewed lease: %v", err)
	}
	recovered, err = repo.RecoverExpiredAttempts(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("recover final-attempt lease = %d, error %v; want 1", recovered, err)
	}
	failingStored, err := repo.FindByID(ctx, failing.ID)
	if err != nil {
		t.Fatalf("read failed recovery job: %v", err)
	}
	failingHistory, err := repo.FindAttemptsByJobID(ctx, failing.ID)
	if err != nil || len(failingHistory) != 1 {
		t.Fatalf("failed recovery history = %d records, error %v; want 1", len(failingHistory), err)
	}
	failureMatches := failingStored.CurrentState == job.Failed && failingStored.RetryAt == nil &&
		failingHistory[0].Outcome == job.AttemptAbandoned && failingHistory[0].RecoveredAt != nil &&
		failingHistory[0].EndedAt == nil && !failingHistory[0].DurationKnown &&
		failingHistory[0].LastHeartbeatAt.Equal(heartbeatBefore) &&
		failingHistory[0].FailureReason == failingStored.FailureReason
	t.Logf("step 18: failed recovery job state=%s retryAt=%v reason=%q; attempt outcome=%s recovered=%v ended=%v duration-known=%t heartbeat-unchanged=%t; matches=%t", failingStored.CurrentState, failingStored.RetryAt, failingStored.FailureReason, failingHistory[0].Outcome, failingHistory[0].RecoveredAt, failingHistory[0].EndedAt, failingHistory[0].DurationKnown, failingHistory[0].LastHeartbeatAt.Equal(heartbeatBefore), failureMatches)
	if !failureMatches {
		t.Errorf("failed recovery fields did not match expected terminal abandonment: job=%#v attempt=%#v", failingStored, failingHistory[0])
	}

	t.Log("step 19: schedule a separate retry and use UpdateState to clear RetryAt")
	stateJob, err := repo.CreateJob(ctx, run.ID, "state-update-test", "clear-retry-at", 2)
	if err != nil {
		t.Fatalf("create UpdateState job: %v", err)
	}
	stateClaim, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(stateClaim) != 1 || stateClaim[0].ID != stateJob.ID {
		t.Fatalf("claim UpdateState job = %#v, error %v; want job %d", stateClaim, err, stateJob.ID)
	}
	stateRetryAt := time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond)
	if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{
		JobID: stateJob.ID, AttemptID: stateClaim[0].CurrentAttemptID, AttemptNumber: stateClaim[0].AttemptCount,
		State: job.Stalled, Duration: 9 * time.Millisecond, RetryAt: &stateRetryAt,
		ErrorCategory: job.ErrorTemporary, FailureReason: "state-update setup",
	}); err != nil {
		t.Fatalf("save UpdateState setup retry: %v", err)
	}
	if err := repo.UpdateState(ctx, stateJob.ID, job.Running); err != nil {
		t.Fatalf("UpdateState: %v", err)
	}
	stateAfter, err := repo.FindByID(ctx, stateJob.ID)
	if err != nil {
		t.Fatalf("read UpdateState result: %v", err)
	}
	stateMatches := stateAfter.CurrentState == job.Running && stateAfter.RetryAt == nil
	t.Logf("step 20: UpdateState result state=%s RetryAt=%v; want RUNNING and nil; matches=%t", stateAfter.CurrentState, stateAfter.RetryAt, stateMatches)
	if !stateMatches {
		t.Errorf("UpdateState did not clear RetryAt: state=%s RetryAt=%v", stateAfter.CurrentState, stateAfter.RetryAt)
	}
}
