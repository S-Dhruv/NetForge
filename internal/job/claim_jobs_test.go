package job

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMemoryRepository_ClaimJobs(t *testing.T) {
	t.Log("setting up three jobs with different retry limits")
	ctx := context.Background()
	repo := NewMemoryRepository()

	runID := int64(1)
	retryLimits := []int64{2, 5, 1}
	for _, retryLimit := range retryLimits {
		_, err := repo.CreateJob(ctx, runID, "test", "payload", retryLimit)
		if err != nil {
			t.Fatalf("create job: %v", err)
		}
	}

	claimed, err := repo.ClaimJobs(ctx, 2)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if len(claimed) != 2 {
		t.Fatalf("expected 2 claimed, got %d", len(claimed))
	}
	t.Logf("first claim returned %d jobs", len(claimed))
	for i, j := range claimed {
		t.Logf("claimed job id=%d state=%s attempt=%d retry-limit=%d", j.ID, j.CurrentState, j.AttemptCount, j.RetryLimit)
		if j.CurrentState != Running {
			t.Errorf("job %d: expected RUNNING, got %s", j.ID, j.CurrentState)
		}
		if j.AttemptCount != 1 {
			t.Errorf("job %d: expected attempt count 1 after first claim, got %d", j.ID, j.AttemptCount)
		}
		if j.RetryLimit != retryLimits[i] {
			t.Errorf("job %d: expected retry limit %d, got %d", j.ID, retryLimits[i], j.RetryLimit)
		}
	}

	all, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		t.Fatalf("find by run: %v", err)
	}
	var waiting int
	for _, j := range all {
		if j.CurrentState == Waiting {
			waiting++
		}
	}
	if waiting != 1 {
		t.Fatalf("expected 1 WAITING job left, got %d", waiting)
	}
	t.Log("confirmed one job remains WAITING")

	// A stalled job is claimable again, and each claim increments its attempt count.
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: claimed[0].ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: Stalled, ErrorCategory: ErrorTemporary, FailureReason: "temporary failure",
	}); err != nil {
		t.Fatalf("finish attempt as stalled: %v", err)
	}
	t.Logf("job id=%d moved to STALLED; claiming it again", claimed[0].ID)
	retried, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("reclaim stalled job: %v", err)
	}
	if len(retried) != 1 {
		t.Fatalf("expected one reclaimed job, got %d", len(retried))
	}
	if retried[0].ID != claimed[0].ID {
		t.Fatalf("reclaimed job id %d, want stalled job %d", retried[0].ID, claimed[0].ID)
	}
	if retried[0].AttemptCount != 2 {
		t.Errorf("reclaimed job attempt count %d, want 2", retried[0].AttemptCount)
	}
	t.Logf("reclaimed job id=%d now has attempt=%d", retried[0].ID, retried[0].AttemptCount)

	empty, err := repo.ClaimJobs(ctx, 0)
	if err != nil {
		t.Fatalf("claim zero: %v", err)
	}
	if empty != nil && len(empty) != 0 {
		t.Fatalf("expected nil or empty slice for n<=0, got %v", empty)
	}
	t.Log("zero-capacity claim returned no jobs")
}

func TestMemoryRepository_ClaimJobsWaitsUntilRetryAt(t *testing.T) {
	t.Log("step 1: claim once, save a future retry time, and confirm the job is withheld")
	ctx := context.Background()
	repo := NewMemoryRepository()
	current, err := repo.CreateJob(ctx, 1, "test", "scheduled-retry", 2)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}

	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("initial claim = %d jobs, error %v; want 1 job", len(claimed), err)
	}

	retryAt := time.Now().Add(40 * time.Millisecond)
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: current.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: Stalled, Duration: 5 * time.Millisecond, RetryAt: &retryAt,
		ErrorCategory: ErrorTemporary, FailureReason: "network timeout",
	}); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}

	tooEarly, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("claim before retry time: %v", err)
	}
	if len(tooEarly) != 0 {
		t.Fatalf("claimed %d jobs before retry time, want none", len(tooEarly))
	}
	t.Logf("step 2: claim before RetryAt returned %d jobs; expected 0; matches=true", len(tooEarly))

	wait := time.Until(retryAt)
	if wait > 0 {
		timer := time.NewTimer(wait + 5*time.Millisecond)
		<-timer.C
	}

	due, err := repo.ClaimJobs(ctx, 1)
	if err != nil {
		t.Fatalf("claim after retry time: %v", err)
	}
	if len(due) != 1 || due[0].ID != current.ID {
		t.Fatalf("claim after retry time = %#v, want job %d", due, current.ID)
	}
	if due[0].RetryAt != nil {
		t.Fatalf("claimed job still has retry time %v, want it cleared", due[0].RetryAt)
	}
	t.Logf("step 3: claim after RetryAt returned job=%d attempt=%d RetryAt=%v; expected due job and cleared time; matches=true", due[0].ID, due[0].AttemptCount, due[0].RetryAt)
}

func TestMemoryRepository_NextRetryAtReturnsEarliest(t *testing.T) {
	t.Log("step 1: create two stalled jobs with different future retry times")
	ctx := context.Background()
	repo := NewMemoryRepository()
	first, err := repo.CreateJob(ctx, 1, "test", "later-retry", 2)
	if err != nil {
		t.Fatalf("create first job: %v", err)
	}
	second, err := repo.CreateJob(ctx, 1, "test", "earlier-retry", 2)
	if err != nil {
		t.Fatalf("create second job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 2)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("initial claim = %d jobs, error %v; want 2 jobs", len(claimed), err)
	}

	later := time.Now().Add(time.Minute)
	earlier := later.Add(-30 * time.Second)
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: first.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: Stalled, Duration: time.Millisecond, RetryAt: &later,
		ErrorCategory: ErrorTemporary, FailureReason: "temporary failure",
	}); err != nil {
		t.Fatalf("schedule first retry: %v", err)
	}
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: second.ID, AttemptID: claimed[1].CurrentAttemptID, AttemptNumber: claimed[1].AttemptCount,
		State: Stalled, Duration: time.Millisecond, RetryAt: &earlier,
		ErrorCategory: ErrorTemporary, FailureReason: "temporary failure",
	}); err != nil {
		t.Fatalf("schedule second retry: %v", err)
	}

	next, err := repo.NextRetryAt(ctx)
	if err != nil {
		t.Fatalf("find next retry: %v", err)
	}
	if next == nil || !next.Equal(earlier) {
		t.Fatalf("next retry = %v, want earliest time %v", next, earlier)
	}
	t.Logf("step 2: NextRetryAt=%v expected-earliest=%v; matches=true", next, earlier)
}

func TestMemoryRepository_RenewsAndRecoversAttemptLease(t *testing.T) {
	t.Log("step 1: claim an attempt and inspect initial lease timestamps")
	ctx := context.Background()
	repo := NewMemoryRepository()
	created, err := repo.CreateJob(ctx, 1, "test", "lease-recovery", 3)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d jobs, error %v; want 1", len(claimed), err)
	}
	attemptID := claimed[0].CurrentAttemptID
	startedAttempt := repo.attempts[attemptID]
	t.Logf("step 2: initial outcome=%s started=%s heartbeat=%s expiry=%s", startedAttempt.Outcome, startedAttempt.StartedAt, startedAttempt.LastHeartbeatAt, startedAttempt.LeaseExpiresAt)
	if startedAttempt.Outcome != AttemptInProgress || startedAttempt.StartedAt.IsZero() ||
		!startedAttempt.LastHeartbeatAt.Equal(startedAttempt.StartedAt) ||
		!startedAttempt.LeaseExpiresAt.After(startedAttempt.StartedAt) {
		t.Fatalf("claim did not create a lease-backed attempt start: %#v", startedAttempt)
	}
	firstHeartbeat := repo.attempts[attemptID].LastHeartbeatAt
	owned, err := repo.RenewLease(ctx, created.ID, attemptID, claimed[0].AttemptCount, LeaseDuration)
	t.Logf("step 3: RenewLease returned owned=%t error=%v", owned, err)
	if err != nil || !owned {
		t.Fatalf("renew lease = %v, error %v; want owned", owned, err)
	}
	if !repo.attempts[attemptID].LastHeartbeatAt.After(firstHeartbeat) {
		t.Fatal("successful renewal did not advance last heartbeat")
	}
	t.Logf("step 4: renewed heartbeat=%s expiry=%s", repo.attempts[attemptID].LastHeartbeatAt, repo.attempts[attemptID].LeaseExpiresAt)

	t.Log("step 5: simulate passage beyond expiry without another renewal")
	repo.mu.Lock()
	repo.attempts[attemptID].LeaseExpiresAt = time.Now().UTC().Add(-time.Second)
	repo.mu.Unlock()
	recovered, err := repo.RecoverExpiredAttempts(ctx)
	t.Logf("step 6: recovery returned recovered=%d error=%v; want 1 and nil", recovered, err)
	if err != nil || recovered != 1 {
		t.Fatalf("recover expired attempts = %d, error %v; want 1", recovered, err)
	}

	stored, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find recovered job: %v", err)
	}
	if stored.CurrentState != Stalled || stored.RetryAt == nil || stored.ConsecutiveAbandonedAttempts != 1 {
		t.Fatalf("recovered job = state %s, retry %v, abandonment count %d", stored.CurrentState, stored.RetryAt, stored.ConsecutiveAbandonedAttempts)
	}
	if !strings.Contains(stored.FailureReason, "lease expired") {
		t.Fatalf("failure reason %q should explain lease expiry", stored.FailureReason)
	}
	history, err := repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("attempt history = %d records, error %v; want 1", len(history), err)
	}
	if history[0].Outcome != AttemptAbandoned || history[0].RecoveredAt == nil || history[0].EndedAt != nil || history[0].DurationKnown {
		t.Fatalf("abandoned attempt has wrong closure data: %#v", history[0])
	}
	t.Logf("step 7: recovered attempt outcome=%s recovered-at=%v ended-at=%v duration-known=%t", history[0].Outcome, history[0].RecoveredAt, history[0].EndedAt, history[0].DurationKnown)
	if !history[0].LastHeartbeatAt.Equal(repo.attempts[attemptID].LastHeartbeatAt) {
		t.Fatal("recovery did not preserve last known heartbeat")
	}
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: created.ID, AttemptID: attemptID, AttemptNumber: 1, State: Completed,
	}); err == nil {
		t.Fatal("stale attempt outcome succeeded after recovery")
	}
}

func TestMemoryRepository_RecordsWorkerPickupOnLiveAttempt(t *testing.T) {
	t.Log("create, claim, and record the worker that picked up a queue entry")
	repo := NewMemoryRepository()
	ctx := context.Background()
	created, err := repo.CreateJob(ctx, 721, "test", "worker-pickup", 1)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim job = %d rows, err=%v", len(claimed), err)
	}
	owned, err := repo.RecordAttemptWorker(ctx, created.ID, claimed[0].CurrentAttemptID, claimed[0].AttemptCount, "host/pid-1/worker-2")
	if err != nil || !owned {
		t.Fatalf("RecordAttemptWorker = owned %t, err=%v; want true", owned, err)
	}
	history, err := repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 1 || history[0].WorkerID != "host/pid-1/worker-2" {
		t.Fatalf("attempt worker history = %#v, err=%v", history, err)
	}
	if owned, err := repo.RecordAttemptWorker(ctx, created.ID, claimed[0].CurrentAttemptID+1, claimed[0].AttemptCount, "stale-worker"); err != nil || owned {
		t.Fatalf("stale pickup recorded owned=%t, err=%v; want false", owned, err)
	}
}

func TestMemoryRepository_UpdateAttemptOutcomePersistsEveryField(t *testing.T) {
	t.Log("step 1: create and claim one job")
	ctx := context.Background()
	repo := NewMemoryRepository()
	created, err := repo.CreateJob(ctx, 1, "fetch", "outcome-fields", 2)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d jobs, error %v; want 1", len(claimed), err)
	}

	t.Log("step 2: persist a STALLED outcome with retry time, duration, category, and reason")
	duration := 37 * time.Millisecond
	retryAt := time.Now().UTC().Add(time.Minute)
	result := AttemptResult{
		JobID: created.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: Stalled, Duration: duration, RetryAt: &retryAt,
		ErrorCategory: ErrorTemporary, FailureReason: "upstream timed out",
	}
	if err := repo.UpdateAttemptOutcome(ctx, result); err != nil {
		t.Fatalf("update outcome: %v", err)
	}

	t.Log("step 3: read job and attempt history, then compare every persisted outcome field")
	gotJob, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	history, err := repo.FindAttemptsByJobID(ctx, created.ID)
	if err != nil || len(history) != 1 {
		t.Fatalf("attempt history = %d records, error %v; want 1", len(history), err)
	}
	gotAttempt := history[0]
	jobMatches := gotJob.CurrentState == result.State && gotJob.LatestAttemptDuration == duration &&
		gotJob.RetryAt != nil && gotJob.RetryAt.Equal(retryAt) && gotJob.FailureReason == result.FailureReason
	attemptMatches := gotAttempt.ID == result.AttemptID && gotAttempt.JobID == result.JobID &&
		gotAttempt.AttemptNumber == result.AttemptNumber && gotAttempt.Outcome == AttemptOutcome(result.State) &&
		gotAttempt.EndedAt != nil && gotAttempt.DurationKnown && gotAttempt.Duration == duration &&
		gotAttempt.ErrorCategory == result.ErrorCategory && gotAttempt.FailureReason == result.FailureReason
	t.Logf("job actual={state:%s duration:%s retryAt:%v reason:%q}; matches=%t", gotJob.CurrentState, gotJob.LatestAttemptDuration, gotJob.RetryAt, gotJob.FailureReason, jobMatches)
	t.Logf("attempt actual={id:%d job:%d number:%d outcome:%s ended:%v duration:%s known:%t category:%s reason:%q}; matches=%t", gotAttempt.ID, gotAttempt.JobID, gotAttempt.AttemptNumber, gotAttempt.Outcome, gotAttempt.EndedAt, gotAttempt.Duration, gotAttempt.DurationKnown, gotAttempt.ErrorCategory, gotAttempt.FailureReason, attemptMatches)
	if !jobMatches {
		t.Errorf("job outcome fields did not match requested result: %#v", gotJob)
	}
	if !attemptMatches {
		t.Errorf("attempt outcome fields did not match requested result: %#v", gotAttempt)
	}
}

func TestMemoryRepository_StopsAfterThreeConsecutiveAbandonedAttempts(t *testing.T) {
	t.Log("step 1: repeatedly let three claimed leases expire and recover them")
	ctx := context.Background()
	repo := NewMemoryRepository()
	created, err := repo.CreateJob(ctx, 1, "test", "repeated-abandonment", 10)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	for n := int64(1); n <= MaxConsecutiveAbandonments; n++ {
		claimed, err := repo.ClaimJobs(ctx, 1)
		if err != nil || len(claimed) != 1 {
			t.Fatalf("claim attempt %d = %d jobs, error %v", n, len(claimed), err)
		}
		repo.mu.Lock()
		repo.attempts[claimed[0].CurrentAttemptID].LeaseExpiresAt = time.Now().UTC().Add(-time.Second)
		repo.mu.Unlock()
		if recovered, err := repo.RecoverExpiredAttempts(ctx); err != nil || recovered != 1 {
			t.Fatalf("recover attempt %d = %d attempts, error %v", n, recovered, err)
		}
		if n < MaxConsecutiveAbandonments {
			repo.mu.Lock()
			repo.jobs[created.ID].RetryAt = nil
			repo.mu.Unlock()
		}
	}
	stored, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	if stored.CurrentState != Failed || stored.ConsecutiveAbandonedAttempts != MaxConsecutiveAbandonments ||
		!strings.Contains(stored.FailureReason, "human review required") {
		t.Fatalf("after %d abandonments: state %s, count %d, reason %q", MaxConsecutiveAbandonments, stored.CurrentState, stored.ConsecutiveAbandonedAttempts, stored.FailureReason)
	}
	t.Logf("step 2: final state=%s consecutive-abandonments=%d reason=%q; expected FAILED at threshold; matches=true", stored.CurrentState, stored.ConsecutiveAbandonedAttempts, stored.FailureReason)
}

func TestMemoryRepository_NormalOutcomeResetsAbandonmentCount(t *testing.T) {
	t.Log("step 1: recover one abandoned attempt, then complete the next attempt normally")
	ctx := context.Background()
	repo := NewMemoryRepository()
	created, err := repo.CreateJob(ctx, 1, "test", "reset-abandonment", 3)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	first, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(first) != 1 {
		t.Fatalf("claim first attempt = %d jobs, error %v", len(first), err)
	}
	repo.mu.Lock()
	repo.attempts[first[0].CurrentAttemptID].LeaseExpiresAt = time.Now().UTC().Add(-time.Second)
	repo.mu.Unlock()
	if _, err := repo.RecoverExpiredAttempts(ctx); err != nil {
		t.Fatalf("recover first attempt: %v", err)
	}
	repo.mu.Lock()
	repo.jobs[created.ID].RetryAt = nil
	repo.mu.Unlock()
	second, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(second) != 1 {
		t.Fatalf("claim second attempt = %d jobs, error %v", len(second), err)
	}
	if err := repo.UpdateAttemptOutcome(ctx, AttemptResult{
		JobID: created.ID, AttemptID: second[0].CurrentAttemptID, AttemptNumber: second[0].AttemptCount,
		State: Completed, ErrorCategory: NoError, FailureReason: "None",
	}); err != nil {
		t.Fatalf("save normal outcome: %v", err)
	}
	stored, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	if stored.ConsecutiveAbandonedAttempts != 0 {
		t.Fatalf("consecutive abandonment count = %d, want 0", stored.ConsecutiveAbandonedAttempts)
	}
	t.Logf("step 2: consecutive-abandonment count=%d; expected 0; matches=true", stored.ConsecutiveAbandonedAttempts)
}

func TestMemoryRepository_AbandonedAttemptConsumesRetryBudget(t *testing.T) {
	t.Log("step 1: claim a zero-retry job, expire the lease, and recover it")
	ctx := context.Background()
	repo := NewMemoryRepository()
	created, err := repo.CreateJob(ctx, 1, "test", "retry-budget", 0)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim attempt = %d jobs, error %v", len(claimed), err)
	}
	repo.mu.Lock()
	repo.attempts[claimed[0].CurrentAttemptID].LeaseExpiresAt = time.Now().UTC().Add(-time.Second)
	repo.mu.Unlock()
	if recovered, err := repo.RecoverExpiredAttempts(ctx); err != nil || recovered != 1 {
		t.Fatalf("recover attempt = %d, error %v", recovered, err)
	}
	stored, err := repo.FindByID(ctx, created.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	if stored.CurrentState != Failed || !strings.Contains(stored.FailureReason, "retry limit exhausted") {
		t.Fatalf("job after abandoned initial attempt = state %s, reason %q", stored.CurrentState, stored.FailureReason)
	}
	t.Logf("step 2: recovered state=%s reason=%q; expected FAILED with retry-limit reason; matches=true", stored.CurrentState, stored.FailureReason)
}
