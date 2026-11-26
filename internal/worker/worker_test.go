package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"netforge/internal/job"
)

type failingOutcomeStore struct {
	err error
}

type retryWaitObservedStore struct {
	*job.MemoryRepository
	nextRetryQuery chan struct{}
}

type scriptedLeaseStore struct {
	renew func(context.Context, int64, int64, int64, time.Duration) (bool, error)
}

func (scriptedLeaseStore) UpdateState(context.Context, int64, job.State) error { return nil }
func (scriptedLeaseStore) UpdateAttemptOutcome(context.Context, job.AttemptResult) error {
	return nil
}
func (s scriptedLeaseStore) RenewLease(ctx context.Context, jobID, attemptID, number int64, lease time.Duration) (bool, error) {
	return s.renew(ctx, jobID, attemptID, number, lease)
}

func (s *retryWaitObservedStore) NextRetryAt(ctx context.Context) (*time.Time, error) {
	select {
	case s.nextRetryQuery <- struct{}{}:
	default:
	}
	return s.MemoryRepository.NextRetryAt(ctx)
}

func (s failingOutcomeStore) UpdateState(context.Context, int64, job.State) error {
	return nil
}

func (s failingOutcomeStore) UpdateAttemptOutcome(context.Context, job.AttemptResult) error {
	return s.err
}

func (failingOutcomeStore) RenewLease(context.Context, int64, int64, int64, time.Duration) (bool, error) {
	return true, nil
}

func TestRunWithLeaseCancelsHandlerAfterOwnershipLoss(t *testing.T) {
	t.Log("step 1: start a handler and make the lease store confirm that ownership is lost")
	started := make(chan struct{})
	stopped := make(chan struct{})
	store := scriptedLeaseStore{renew: func(context.Context, int64, int64, int64, time.Duration) (bool, error) {
		return false, nil
	}}
	current := &job.Job{ID: 1, CurrentAttemptID: 2, AttemptCount: 1, CurrentState: job.Running}
	err, _, owned := runWithLease(context.Background(), current, func(ctx context.Context, _ *job.Job) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}, store, time.Second, leaseTiming{
		lease: time.Second, renewEvery: time.Millisecond, retryDelay: time.Millisecond, callTimeout: time.Second,
	})
	select {
	case <-started:
	default:
		t.Fatal("handler was not started")
	}
	select {
	case <-stopped:
		t.Log("step 2: canceled handler exited before the worker returned")
	default:
		t.Fatal("worker returned before canceled handler exited")
	}
	if owned {
		t.Fatal("worker still considers itself owner after confirmed ownership loss")
	}
	t.Logf("step 3: handler error=%v still-owner=%t; expected context cancellation and false ownership; matches=%t", err, owned, errors.Is(err, context.Canceled) && !owned)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("handler error = %v, want context.Canceled", err)
	}
}

func TestRunWithLeaseRetriesTransientRenewalErrorOnce(t *testing.T) {
	t.Log("step 1: make the first lease renewal fail transiently and the retry succeed")
	renewals := 0
	secondRenewal := make(chan struct{})
	store := scriptedLeaseStore{renew: func(context.Context, int64, int64, int64, time.Duration) (bool, error) {
		renewals++
		if renewals == 1 {
			return false, errors.New("temporary database error")
		}
		if renewals == 2 {
			close(secondRenewal)
		}
		return true, nil
	}}
	current := &job.Job{ID: 1, CurrentAttemptID: 2, AttemptCount: 1, CurrentState: job.Running}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err, _, owned := runWithLease(ctx, current, func(context.Context, *job.Job) error {
		<-secondRenewal
		cancel()
		return nil
	}, store, time.Second, leaseTiming{
		lease: time.Second, renewEvery: 100 * time.Millisecond, retryDelay: time.Millisecond, callTimeout: time.Second,
	})
	t.Logf("step 2: run completed with error=%v owned=%t renewals=%d; want nil, owned, and exactly 2 renewals", err, owned, renewals)
	if err != nil || !owned {
		t.Fatalf("run with transient renewal error = error %v, owner %v; want success and ownership", err, owned)
	}
	if renewals != 2 {
		t.Fatalf("renewal attempts = %d, want exactly 2", renewals)
	}
}

func TestRunWorkers_FiveJobs(t *testing.T) {
	ctx := context.Background()
	repo := job.NewMemoryRepository()

	type seeded struct {
		payload string
		start   job.State
		want    job.State
	}
	plan := []seeded{
		{payload: "ok-1", start: job.Running, want: job.Completed},
		{payload: "ok-2", start: job.Running, want: job.Completed},
		{payload: "ok-3", start: job.Running, want: job.Completed},
		{payload: "bad-payload", start: job.Running, want: job.Failed},
		{payload: "still-waiting", start: job.Waiting, want: job.Waiting},
	}

	created := make([]*job.Job, 0, len(plan))
	for _, item := range plan {
		current, err := repo.CreateJob(ctx, 1, "work", item.payload, 5)
		if err != nil {
			t.Fatalf("create job %q: %v", item.payload, err)
		}
		t.Logf("created %q id=%d state=%s", item.payload, current.ID, current.CurrentState)
		created = append(created, current)
	}
	claimed, err := repo.ClaimJobs(ctx, 4)
	if err != nil || len(claimed) != 4 {
		t.Fatalf("claim jobs = %d, error %v; want 4", len(claimed), err)
	}
	for i, current := range claimed {
		created[i] = current
		t.Logf("claimed %q id=%d state=%s", current.Payload, current.ID, current.CurrentState)
	}
	t.Logf("left %q id=%d in %s", created[4].Payload, created[4].ID, created[4].CurrentState)

	jobs := make(chan *job.Job, len(created))
	for _, current := range created {
		jobs <- current
		t.Logf("queued %q id=%d", current.Payload, current.ID)
	}
	close(jobs)
	t.Logf("closed channel with %d jobs", len(created))

	handler := func(ctx context.Context, j *job.Job) error {
		if j.Payload == "still-waiting" {
			t.Errorf("handler ran for non-RUNNING job %d", j.ID)
			return nil
		}
		if j.Payload == "bad-payload" {
			t.Logf("handler %q id=%d state=%s -> permanent error", j.Payload, j.ID, j.CurrentState)
			return errors.New("invalid payload")
		}
		t.Logf("handler %q id=%d state=%s -> nil", j.Payload, j.ID, j.CurrentState)
		return nil
	}

	t.Log("starting 2 workers")
	runErr := RunWorkers(ctx, 2, jobs, handler, repo, nil, 3*time.Second)
	t.Logf("workers returned: %v", runErr)
	if runErr == nil {
		t.Fatal("expected an error for the non-RUNNING job")
	}

	for i, item := range plan {
		got, err := repo.FindByID(ctx, created[i].ID)
		if err != nil {
			t.Fatalf("find job %d: %v", created[i].ID, err)
		}
		t.Logf("result %q id=%d state=%s reason=%q want=%s", item.payload, got.ID, got.CurrentState, got.FailureReason, item.want)
		if got.CurrentState != item.want {
			t.Errorf("job %q: state %s, want %s", item.payload, got.CurrentState, item.want)
		}
	}

}

func TestPoolFunction_ClaimsWaitingJobs(t *testing.T) {
	ctx := context.Background()
	repo := job.NewMemoryRepository()

	ids := make([]int64, 0, 5)
	for i := 1; i <= 5; i++ {
		current, err := repo.CreateJob(ctx, 1, "work", "payload-"+string(rune('0'+i)), 5)
		if err != nil {
			t.Fatalf("create job: %v", err)
		}
		if current.CurrentState != job.Waiting {
			t.Fatalf("job %d starts %s, want WAITING", current.ID, current.CurrentState)
		}
		ids = append(ids, current.ID)
	}

	err := PoolFunction(ctx, 2, func(ctx context.Context, j *job.Job) error { return nil }, repo, 3*time.Second)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}

	for _, id := range ids {
		got, err := repo.FindByID(ctx, id)
		if err != nil {
			t.Fatalf("find %d: %v", id, err)
		}
		if got.CurrentState != job.Completed {
			t.Errorf("job %d state %s, want COMPLETED", id, got.CurrentState)
		}
	}
}

func TestPoolFunction_WaitsForScheduledRetryThenRunsIt(t *testing.T) {
	t.Log("step 1: schedule a future retry, start the pool, and record when the handler begins")
	ctx := context.Background()
	repo := job.NewMemoryRepository()
	current, err := repo.CreateJob(ctx, 1, "work", "retry-after-delay", 2)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("initial claim = %d jobs, error %v; want 1 job", len(claimed), err)
	}

	retryAt := time.Now().Add(60 * time.Millisecond)
	if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{
		JobID: current.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: job.Stalled, Duration: 5 * time.Millisecond, RetryAt: &retryAt,
		ErrorCategory: job.ErrorTemporary, FailureReason: "network timeout",
	}); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}

	handlerStarted := make(chan time.Time, 1)
	err = PoolFunction(ctx, 1, func(context.Context, *job.Job) error {
		handlerStarted <- time.Now()
		return nil
	}, repo, time.Second)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	startedAt := <-handlerStarted
	if startedAt.Before(retryAt) {
		t.Fatalf("handler started at %s before retry eligibility %s", startedAt, retryAt)
	}
	t.Logf("step 2: handler started at %s; retry eligible at %s; matches=true", startedAt, retryAt)

	got, err := repo.FindByID(ctx, current.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	if got.CurrentState != job.Completed {
		t.Errorf("job state %s, want COMPLETED", got.CurrentState)
	}
	if got.AttemptCount != 2 {
		t.Errorf("attempt count %d, want 2", got.AttemptCount)
	}
	t.Logf("step 3: final state=%s attempt-count=%d; expected COMPLETED on attempt 2; matches=%t", got.CurrentState, got.AttemptCount, got.CurrentState == job.Completed && got.AttemptCount == 2)
}

func TestPoolFunction_CancelDuringScheduledRetryWait(t *testing.T) {
	t.Log("step 1: arrange a future scheduled retry and observe whether the claimer calls NextRetryAt")
	baseRepo := job.NewMemoryRepository()
	current, err := baseRepo.CreateJob(context.Background(), 1, "work", "delayed", 2)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := baseRepo.ClaimJobs(context.Background(), 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("initial claim = %d jobs, error %v; want 1 job", len(claimed), err)
	}
	retryAt := time.Now().Add(time.Hour)
	if err := baseRepo.UpdateAttemptOutcome(context.Background(), job.AttemptResult{
		JobID: current.ID, AttemptID: claimed[0].CurrentAttemptID, AttemptNumber: claimed[0].AttemptCount,
		State: job.Stalled, Duration: 5 * time.Millisecond, RetryAt: &retryAt,
		ErrorCategory: job.ErrorTemporary, FailureReason: "network timeout",
	}); err != nil {
		t.Fatalf("schedule retry: %v", err)
	}

	repo := &retryWaitObservedStore{
		MemoryRepository: baseRepo,
		nextRetryQuery:   make(chan struct{}, 1),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handlerCalled := make(chan struct{}, 1)
	result := make(chan error, 1)
	go func() {
		result <- PoolFunction(ctx, 1, func(context.Context, *job.Job) error {
			handlerCalled <- struct{}{}
			return nil
		}, repo, time.Second)
	}()

	select {
	case <-repo.nextRetryQuery:
		t.Log("step 2: claimer called NextRetryAt before waiting")
		cancel()
	case <-time.After(time.Second):
		t.Fatal("claimer did not check for a scheduled retry")
	}

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("pool error %v, want context.Canceled", err)
		}
	case <-time.After(time.Second):
		t.Fatal("pool did not stop after cancellation during retry wait")
	}
	t.Log("step 3: claimer returned after cancellation during retry wait; outcome matches")
	select {
	case <-handlerCalled:
		t.Fatal("handler ran before the scheduled retry time")
	default:
	}
}

func TestPoolFunction_CancelBeforeClaim(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := job.NewMemoryRepository()

	current, err := repo.CreateJob(context.Background(), 1, "work", "never-claimed", 5)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}

	err = PoolFunction(ctx, 1, func(ctx context.Context, j *job.Job) error {
		t.Errorf("handler ran for job %d", j.ID)
		return nil
	}, repo, 3*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pool error %v, want context.Canceled", err)
	}

	got, err := repo.FindByID(context.Background(), current.ID)
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	if got.CurrentState != job.Waiting {
		t.Errorf("job state %s, want WAITING", got.CurrentState)
	}
}

func TestPoolFunction_CancelBetweenJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repo := job.NewMemoryRepository()

	ids := make([]int64, 0, 4)
	for i := 0; i < 4; i++ {
		current, err := repo.CreateJob(context.Background(), 1, "work", "payload", 5)
		if err != nil {
			t.Fatalf("create job: %v", err)
		}
		ids = append(ids, current.ID)
	}

	started := make(chan struct{}, 1)
	go func() {
		<-started
		cancel()
	}()

	err := PoolFunction(ctx, 1, func(ctx context.Context, j *job.Job) error {
		started <- struct{}{}
		<-ctx.Done()
		return nil
	}, repo, 3*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pool error %v, want context.Canceled", err)
	}

	var completed, waiting int
	for _, id := range ids {
		got, findErr := repo.FindByID(context.Background(), id)
		if findErr != nil {
			t.Fatalf("find %d: %v", id, findErr)
		}
		switch got.CurrentState {
		case job.Completed:
			completed++
		case job.Waiting:
			waiting++
		default:
			t.Errorf("job %d state %s", id, got.CurrentState)
		}
	}
	if completed != 1 || waiting != 3 {
		t.Fatalf("completed %d, waiting %d, want 1 and 3", completed, waiting)
	}
}

func TestRunWorkers_DeadlineStallsSlowJob(t *testing.T) {
	t.Log("step 1: claim slow and fast jobs; the slow handler will hit its deadline")
	ctx := context.Background()
	repo := job.NewMemoryRepository()

	slow, err := repo.CreateJob(ctx, 1, "work", "slow", 5)
	if err != nil {
		t.Fatalf("create slow job: %v", err)
	}
	fast, err := repo.CreateJob(ctx, 1, "work", "fast", 5)
	if err != nil {
		t.Fatalf("create fast job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 2)
	if err != nil || len(claimed) != 2 {
		t.Fatalf("claim jobs = %d, error %v; want 2", len(claimed), err)
	}
	slow, fast = claimed[0], claimed[1]

	jobs := make(chan *job.Job, 2)
	jobs <- slow
	jobs <- fast
	close(jobs)

	err = RunWorkers(ctx, 2, jobs, func(ctx context.Context, j *job.Job) error {
		if j.Payload == "slow" {
			<-ctx.Done()
			return job.ErrNetworkTimeout
		}
		return nil
	}, repo, nil, 30*time.Millisecond)
	if err != nil {
		t.Fatalf("workers: %v", err)
	}

	gotSlow, err := repo.FindByID(ctx, slow.ID)
	if err != nil {
		t.Fatalf("find slow: %v", err)
	}
	if gotSlow.CurrentState != job.Stalled {
		t.Errorf("slow job state %s, want STALLED", gotSlow.CurrentState)
	}
	slowMatches := gotSlow.CurrentState == job.Stalled && gotSlow.RetryAt != nil && gotSlow.RetryAt.After(time.Now())
	t.Logf("step 2: slow handler result state=%s RetryAt=%v; want STALLED with future retry; matches=%t", gotSlow.CurrentState, gotSlow.RetryAt, slowMatches)
	if !slowMatches {
		t.Errorf("slow handler retry outcome mismatch: state=%s RetryAt=%v", gotSlow.CurrentState, gotSlow.RetryAt)
	}

	gotFast, err := repo.FindByID(ctx, fast.ID)
	if err != nil {
		t.Fatalf("find fast: %v", err)
	}
	if gotFast.CurrentState != job.Completed {
		t.Errorf("fast job state %s, want COMPLETED", gotFast.CurrentState)
	}
	t.Logf("step 3: fast handler result state=%s; want COMPLETED; matches=%t", gotFast.CurrentState, gotFast.CurrentState == job.Completed)
}

func TestRunWorkers_RecordsLatestAttemptDuration(t *testing.T) {
	t.Log("creating one RUNNING job whose handler sleeps briefly")
	ctx := context.Background()
	repo := job.NewMemoryRepository()
	current, err := repo.CreateJob(ctx, 1, "work", "timed", 5)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim job = %d, error %v; want 1", len(claimed), err)
	}
	current = claimed[0]

	jobs := make(chan *job.Job, 1)
	jobs <- current
	close(jobs)

	minimumDuration := 10 * time.Millisecond
	err = RunWorkers(ctx, 1, jobs, func(ctx context.Context, j *job.Job) error {
		t.Logf("handler started for job id=%d", j.ID)
		time.Sleep(minimumDuration)
		t.Logf("handler finished for job id=%d", j.ID)
		return nil
	}, repo, nil, time.Second)
	if err != nil {
		t.Fatalf("workers: %v", err)
	}

	got, err := repo.FindByID(ctx, current.ID)
	if err != nil {
		t.Fatalf("find job: %v", err)
	}
	if got.LatestAttemptDuration < minimumDuration {
		t.Errorf("latest attempt duration %s, want at least %s", got.LatestAttemptDuration, minimumDuration)
	}
	t.Logf("stored state=%s latest-duration=%s", got.CurrentState, got.LatestAttemptDuration)
}

func TestRunWorkers_OutcomeBranches(t *testing.T) {
	temporaryErr := job.ErrNetworkTimeout
	permanentErr := errors.New("invalid payload")
	tests := []struct {
		name         string
		retryLimit   int64
		attemptCount int64
		handlerErr   error
		wantState    job.State
		wantRetryAt  bool
	}{
		{name: "success on first attempt", retryLimit: 5, attemptCount: 1, wantState: job.Completed},
		{name: "success on final attempt", retryLimit: 5, attemptCount: 6, wantState: job.Completed},
		{name: "permanent error fails immediately", retryLimit: 5, attemptCount: 1, handlerErr: permanentErr, wantState: job.Failed},
		{name: "temporary error leaves retries", retryLimit: 5, attemptCount: 5, handlerErr: temporaryErr, wantState: job.Stalled, wantRetryAt: true},
		{name: "temporary error exhausts retries", retryLimit: 5, attemptCount: 6, handlerErr: temporaryErr, wantState: job.Failed},
		{name: "zero retries fails on initial error", retryLimit: 0, attemptCount: 1, handlerErr: temporaryErr, wantState: job.Failed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Logf("starting case: retries=%d attempt=%d handler-error=%v want-state=%s", tt.retryLimit, tt.attemptCount, tt.handlerErr, tt.wantState)
			ctx := context.Background()
			repo := job.NewMemoryRepository()
			created, err := repo.CreateJob(ctx, 1, "work", "payload", tt.retryLimit)
			if err != nil {
				t.Fatalf("create job: %v", err)
			}
			for attemptNumber := int64(1); attemptNumber < tt.attemptCount; attemptNumber++ {
				prior, err := repo.ClaimJobs(ctx, 1)
				if err != nil || len(prior) != 1 {
					t.Fatalf("claim setup attempt %d = %d jobs, error %v", attemptNumber, len(prior), err)
				}
				if err := repo.UpdateAttemptOutcome(ctx, job.AttemptResult{
					JobID: prior[0].ID, AttemptID: prior[0].CurrentAttemptID, AttemptNumber: prior[0].AttemptCount,
					State: job.Stalled, ErrorCategory: job.ErrorTemporary, FailureReason: "setup retry",
				}); err != nil {
					t.Fatalf("finish setup attempt %d: %v", attemptNumber, err)
				}
			}
			claimed, err := repo.ClaimJobs(ctx, 1)
			if err != nil || len(claimed) != 1 {
				t.Fatalf("claim target attempt = %d jobs, error %v; want 1", len(claimed), err)
			}
			if claimed[0].ID != created.ID {
				t.Fatalf("claimed job id=%d, want created job id=%d", claimed[0].ID, created.ID)
			}
			t.Logf("target claim returned job id=%d attempt=%d; matches=true", claimed[0].ID, claimed[0].AttemptCount)
			current := claimed[0]

			jobs := make(chan *job.Job, 1)
			jobs <- current
			close(jobs)
			handlerCalls := 0
			err = RunWorkers(ctx, 1, jobs, func(context.Context, *job.Job) error {
				handlerCalls++
				t.Logf("handler called for attempt %d", tt.attemptCount)
				return tt.handlerErr
			}, repo, nil, time.Second)
			if err != nil {
				t.Fatalf("workers: %v", err)
			}
			if handlerCalls != 1 {
				t.Fatalf("handler called %d times, want 1", handlerCalls)
			}

			got, err := repo.FindByID(ctx, current.ID)
			if err != nil {
				t.Fatalf("find job: %v", err)
			}
			if got.CurrentState != tt.wantState {
				t.Errorf("state %s, want %s", got.CurrentState, tt.wantState)
			}
			if tt.wantRetryAt {
				if got.RetryAt == nil || !got.RetryAt.After(time.Now()) {
					t.Errorf("retry time %v, want a future time", got.RetryAt)
				}
			} else if got.RetryAt != nil {
				t.Errorf("retry time %v, want none", got.RetryAt)
			}
			if tt.handlerErr != nil && got.FailureReason != tt.handlerErr.Error() {
				t.Errorf("failure reason %q, want %q", got.FailureReason, tt.handlerErr.Error())
			}
			history, err := repo.FindAttemptsByJobID(ctx, got.ID)
			if err != nil || int64(len(history)) != tt.attemptCount {
				t.Fatalf("attempt history = %d records, error %v; want %d", len(history), err, tt.attemptCount)
			}
			latestAttempt := history[len(history)-1]
			if tt.handlerErr != nil && latestAttempt.FailureReason != tt.handlerErr.Error() {
				t.Errorf("attempt failure reason %q, want %q", latestAttempt.FailureReason, tt.handlerErr.Error())
			}
			t.Logf("case finished with state=%s attempt=%d duration=%s", got.CurrentState, got.AttemptCount, got.LatestAttemptDuration)
			t.Logf("expected state=%s actual state=%s matches=%t", tt.wantState, got.CurrentState, got.CurrentState == tt.wantState)
		})
	}
}

func TestRunWorkers_RejectsNilJob(t *testing.T) {
	t.Log("sending nil job; handler should be skipped and worker should report the input error")
	jobs := make(chan *job.Job, 1)
	jobs <- nil
	close(jobs)
	handlerCalled := false
	err := RunWorkers(context.Background(), 1, jobs, func(context.Context, *job.Job) error {
		handlerCalled = true
		return nil
	}, job.NewMemoryRepository(), nil, time.Second)
	if err == nil {
		t.Fatal("expected nil job to be reported")
	}
	if handlerCalled {
		t.Fatal("handler ran for nil job")
	}
}

func TestRunWorkers_ReturnsOutcomePersistenceError(t *testing.T) {
	t.Log("forcing outcome persistence to fail and checking the worker returns that error")
	ctx := context.Background()
	repo := job.NewMemoryRepository()
	current, err := repo.CreateJob(ctx, 1, "work", "payload", 5)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(ctx, 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim job = %d, error %v; want 1", len(claimed), err)
	}
	current = claimed[0]

	wantErr := errors.New("write failed")
	jobs := make(chan *job.Job, 1)
	jobs <- current
	close(jobs)
	err = RunWorkers(ctx, 1, jobs, func(context.Context, *job.Job) error {
		return nil
	}, failingOutcomeStore{err: wantErr}, nil, time.Second)
	if !errors.Is(err, wantErr) {
		t.Fatalf("workers error %v, want %v", err, wantErr)
	}
}

func TestRunWorkers_StopsAfterContextCancellationWhileSignaling(t *testing.T) {
	t.Log("cancelling the pool context before the worker tries to signal a free slot")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := job.NewMemoryRepository()
	current, err := repo.CreateJob(context.Background(), 1, "work", "payload", 5)
	if err != nil {
		t.Fatalf("create job: %v", err)
	}
	claimed, err := repo.ClaimJobs(context.Background(), 1)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim job = %d, error %v; want 1", len(claimed), err)
	}
	current = claimed[0]
	jobs := make(chan *job.Job, 1)
	jobs <- current
	close(jobs)

	// With no receiver, the free-slot send cannot proceed; the cancelled context
	// lets the worker stop instead of blocking forever.
	err = RunWorkers(ctx, 1, jobs, func(ctx context.Context, _ *job.Job) error {
		<-ctx.Done()
		return job.ErrNetworkTimeout
	}, repo, make(chan struct{}), time.Second)
	if err != nil {
		t.Fatalf("workers: %v", err)
	}
}
