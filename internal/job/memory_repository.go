package job

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

type MemoryRepository struct {
	jobs        map[int64]*Job
	attempts    map[int64]*Attempt
	outputs     map[int64]*Output
	nextAttempt int64
	mu          sync.RWMutex
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		jobs:     make(map[int64]*Job),
		attempts: make(map[int64]*Attempt),
		outputs:  make(map[int64]*Output),
	}
}

func (r *MemoryRepository) FindByID(ctx context.Context, id int64) (*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	currentJob := r.jobs[id]
	defer r.mu.RUnlock()

	if currentJob == nil {
		return nil, errors.New("No ID entered")
	}

	return currentJob, nil
}

func (r *MemoryRepository) FindByRunID(ctx context.Context, runId int64) ([]*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	allJobs := make([]*Job, 0)

	r.mu.RLock()
	for _, jobDetails := range r.jobs {
		if jobDetails.RunID == runId {
			allJobs = append(allJobs, jobDetails)
		}
	}
	r.mu.RUnlock()

	return allJobs, nil
}

func (r *MemoryRepository) CreateJob(ctx context.Context, runId int64, jobType string, payload string, retryLimit int64) (*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if runId == 0 || jobType == "" || payload == "" || retryLimit < 0 {
		return nil, errors.New("Missing fields")
	}

	newJob := NewJob(runId, jobType, payload, retryLimit)
	if newJob == nil {
		return nil, errors.New("Issue with job creation")
	}

	r.mu.Lock()
	r.jobs[newJob.ID] = newJob
	r.mu.Unlock()

	return newJob, nil
}

func (r *MemoryRepository) UpdateState(ctx context.Context, id int64, next State) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	currentJob := r.jobs[id]

	if currentJob == nil {
		return errors.New("No current Job found")
	}

	if err := currentJob.TransitionTo(next); err != nil {
		return err
	}
	currentJob.RetryAt = nil
	return nil
}

// RecordAttemptWorker stores the process worker identity while its claim is live.
func (r *MemoryRepository) RecordAttemptWorker(ctx context.Context, jobID, attemptID, attemptNumber int64, workerID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	currentJob := r.jobs[jobID]
	currentAttempt := r.attempts[attemptID]
	if currentJob == nil || currentAttempt == nil || currentJob.CurrentState != Running || currentJob.AttemptCount != attemptNumber || currentJob.CurrentAttemptID != attemptID || currentAttempt.JobID != jobID || currentAttempt.AttemptNumber != attemptNumber || currentAttempt.Outcome != AttemptInProgress || !currentAttempt.LeaseExpiresAt.After(time.Now().UTC()) {
		return false, nil
	}
	currentAttempt.WorkerID = workerID
	return true, nil
}

// UpdateAttemptOutcome stores the state and elapsed time for a completed handler attempt.
func (r *MemoryRepository) UpdateAttemptOutcome(ctx context.Context, result AttemptResult) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	if result.Output != nil && result.State != Completed {
		return errors.New("job output requires a completed outcome")
	}
	if result.Output != nil && r.outputs[result.JobID] != nil {
		return errors.New("job already has an output")
	}
	currentJob := r.jobs[result.JobID]
	if currentJob == nil {
		return errors.New("No current Job found")
	}
	currentAttempt := r.attempts[result.AttemptID]
	if currentAttempt == nil || currentAttempt.JobID != result.JobID || currentAttempt.AttemptNumber != result.AttemptNumber {
		return errors.New("current attempt not found")
	}
	if currentJob.AttemptCount != result.AttemptNumber || currentJob.CurrentAttemptID != result.AttemptID ||
		currentAttempt.Outcome != AttemptInProgress || !currentAttempt.LeaseExpiresAt.After(time.Now().UTC()) {
		return errors.New("attempt ownership changed before outcome was saved")
	}
	if err := currentJob.TransitionTo(result.State); err != nil {
		return err
	}
	endedAt := time.Now().UTC()
	currentJob.LatestAttemptDuration = result.Duration
	currentJob.RetryAt = cloneTime(result.RetryAt)
	currentJob.FailureReason = result.FailureReason
	currentJob.ConsecutiveAbandonedAttempts = 0
	currentAttempt.EndedAt = &endedAt
	currentAttempt.Outcome = attemptOutcomeForState(result.State)
	currentAttempt.Duration = result.Duration
	currentAttempt.DurationKnown = true
	currentAttempt.ErrorCategory = result.ErrorCategory
	currentAttempt.FailureReason = result.FailureReason
	if result.Output != nil {
		copyOutput := *result.Output
		copyOutput.Raw = append([]byte(nil), result.Output.Raw...)
		r.outputs[result.JobID] = &copyOutput
	}
	return nil
}

func (r *MemoryRepository) FindOutput(ctx context.Context, jobID int64) (*Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.jobs[jobID] == nil || r.jobs[jobID].CurrentState != Completed || r.outputs[jobID] == nil {
		return nil, errors.New("completed output not found")
	}
	copyOutput := *r.outputs[jobID]
	copyOutput.Raw = append([]byte(nil), copyOutput.Raw...)
	return &copyOutput, nil
}

// RenewLease extends the lease only while this attempt still owns a live claim.
func (r *MemoryRepository) RenewLease(ctx context.Context, jobID, attemptID, attemptNumber int64, lease time.Duration) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	now := time.Now().UTC()
	currentJob := r.jobs[jobID]
	currentAttempt := r.attempts[attemptID]
	if currentJob == nil || currentAttempt == nil || currentJob.CurrentState != Running ||
		currentJob.AttemptCount != attemptNumber || currentJob.CurrentAttemptID != attemptID ||
		currentAttempt.AttemptNumber != attemptNumber || currentAttempt.Outcome != AttemptInProgress ||
		!currentAttempt.LeaseExpiresAt.After(now) {
		return false, nil
	}
	currentAttempt.LeaseExpiresAt = now.Add(lease)
	currentAttempt.LastHeartbeatAt = now
	return true, nil
}

// RecoverExpiredAttempts closes expired attempts and schedules or fails their jobs.
func (r *MemoryRepository) RecoverExpiredAttempts(ctx context.Context) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	recovered := 0
	for _, attempt := range r.attempts {
		if attempt.Outcome != AttemptInProgress || attempt.LeaseExpiresAt.After(now) {
			continue
		}
		currentJob := r.jobs[attempt.JobID]
		if currentJob == nil || currentJob.CurrentState != Running || currentJob.CurrentAttemptID != attempt.ID || currentJob.AttemptCount != attempt.AttemptNumber {
			continue
		}

		currentJob.ConsecutiveAbandonedAttempts++
		failureReason := "lease expired before attempt completed"
		nextState := Stalled
		var retryAt *time.Time
		if currentJob.ConsecutiveAbandonedAttempts >= MaxConsecutiveAbandonments || attempt.AttemptNumber > currentJob.RetryLimit {
			nextState = Failed
			if currentJob.ConsecutiveAbandonedAttempts >= MaxConsecutiveAbandonments {
				failureReason += "; three consecutive attempts were abandoned; human review required"
			} else {
				failureReason += "; retry limit exhausted"
			}
		} else {
			delay, err := DefaultRetryDelayPolicy().DelayBeforeRetry(attempt.AttemptNumber)
			if err != nil {
				return recovered, err
			}
			availableAt := now.Add(delay)
			retryAt = &availableAt
		}
		if err := currentJob.TransitionTo(nextState); err != nil {
			return recovered, err
		}
		recoveredAt := now
		attempt.RecoveredAt = &recoveredAt
		attempt.Outcome = AttemptAbandoned
		attempt.Duration = 0
		attempt.DurationKnown = false
		attempt.ErrorCategory = ErrorTemporary
		attempt.FailureReason = failureReason
		currentJob.FailureReason = failureReason
		currentJob.RetryAt = retryAt
		recovered++
	}
	return recovered, nil
}

func attemptOutcomeForState(state State) AttemptOutcome {
	return AttemptOutcome(state)
}

// FindAttemptsByJobID returns the attempt history for a job in attempt order.
func (r *MemoryRepository) FindAttemptsByJobID(ctx context.Context, jobID int64) ([]*Attempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.jobs[jobID] == nil {
		return nil, errors.New("No current Job found")
	}
	attempts := make([]*Attempt, 0)
	for _, current := range r.attempts {
		if current.JobID != jobID {
			continue
		}
		copy := *current
		copy.EndedAt = cloneTime(current.EndedAt)
		copy.RecoveredAt = cloneTime(current.RecoveredAt)
		attempts = append(attempts, &copy)
	}
	sort.Slice(attempts, func(i, j int) bool {
		return attempts[i].AttemptNumber < attempts[j].AttemptNumber
	})
	return attempts, nil
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

// NextRetryAt returns the earliest retry time or active lease expiry.
func (r *MemoryRepository) NextRetryAt(ctx context.Context) (*time.Time, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	var earliest *time.Time
	for _, current := range r.jobs {
		if current.CurrentState == Stalled && current.RetryAt != nil {
			if earliest == nil || current.RetryAt.Before(*earliest) {
				earliest = cloneTime(current.RetryAt)
			}
		}
	}
	for _, attempt := range r.attempts {
		if attempt.Outcome != AttemptInProgress {
			continue
		}
		currentJob := r.jobs[attempt.JobID]
		if currentJob == nil || currentJob.CurrentState != Running || currentJob.CurrentAttemptID != attempt.ID || currentJob.AttemptCount != attempt.AttemptNumber {
			continue
		}
		if earliest == nil || attempt.LeaseExpiresAt.Before(*earliest) {
			next := attempt.LeaseExpiresAt
			earliest = &next
		}
	}
	return earliest, nil
}

func (r *MemoryRepository) ClaimJobs(ctx context.Context, numJobs int) ([]*Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if numJobs <= 0 {
		return nil, nil
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	var eligible []*Job
	now := time.Now().UTC()
	for _, j := range r.jobs {
		if j.CurrentState == Waiting || (j.CurrentState == Stalled && (j.RetryAt == nil || !j.RetryAt.After(now))) {
			eligible = append(eligible, j)
		}
	}
	sort.Slice(eligible, func(i, j int) bool { return eligible[i].ID < eligible[j].ID })

	n := numJobs
	if n > len(eligible) {
		n = len(eligible)
	}

	claimed := make([]*Job, 0, n)
	for i := 0; i < n; i++ {
		j := eligible[i]
		if err := j.TransitionTo(Running); err != nil {
			return nil, err
		}
		j.AttemptCount++
		j.RetryAt = nil
		j.UpdatedAt = now
		r.nextAttempt++
		j.CurrentAttemptID = r.nextAttempt
		r.attempts[j.CurrentAttemptID] = &Attempt{
			ID:              j.CurrentAttemptID,
			JobID:           j.ID,
			AttemptNumber:   j.AttemptCount,
			StartedAt:       now,
			LastHeartbeatAt: now,
			LeaseExpiresAt:  now.Add(LeaseDuration),
			Outcome:         AttemptInProgress,
			ErrorCategory:   NoError,
			FailureReason:   "None",
		}
		claimed = append(claimed, j)
	}
	return claimed, nil
}
