package worker

import (
	"context"
	"errors"
	"fmt"
	"netforge/internal/job"
	"os"
	"sync"
	"time"
)

type Handler func(ctx context.Context, j *job.Job) error
type ResultHandler func(ctx context.Context, j *job.Job) (*job.Output, error)

type Store interface {
	UpdateState(ctx context.Context, id int64, next job.State) error
	UpdateAttemptOutcome(ctx context.Context, result job.AttemptResult) error
	RenewLease(ctx context.Context, jobID, attemptID, attemptNumber int64, lease time.Duration) (bool, error)
}

type AttemptWorkerRecorder interface {
	RecordAttemptWorker(ctx context.Context, jobID, attemptID, attemptNumber int64, workerID string) (bool, error)
}

func RunWorkers(ctx context.Context, n int, jobs <-chan *job.Job, handler Handler, store Store, free chan struct{}, timeout time.Duration) error {
	return RunWorkersWithResult(ctx, n, jobs, func(ctx context.Context, j *job.Job) (*job.Output, error) {
		return nil, handler(ctx, j)
	}, store, free, timeout)
}

// RunWorkersWithResult saves a successful result with its terminal outcome.
func RunWorkersWithResult(ctx context.Context, n int, jobs <-chan *job.Job, handler ResultHandler, store Store, free chan struct{}, timeout time.Duration) error {
	var wg sync.WaitGroup
	var mu sync.Mutex
	var updateErrs []error

	addError := func(err error) {
		mu.Lock()
		updateErrs = append(updateErrs, err)
		mu.Unlock()
	}

	signalFree := func() bool {
		if free == nil {
			return true
		}
		select {
		case free <- struct{}{}:
			return true
		case <-ctx.Done():
			return false
		}
	}

	for i := 0; i < n; i++ {
		workerID := workerIdentity(i + 1)
		wg.Add(1)

		go func(workerID string) {
			defer wg.Done()
			for current := range jobs {
				if current == nil {
					addError(errors.New("worker received a nil job"))
					if !signalFree() {
						return
					}
					continue
				}
				if current.CurrentState != job.Running {
					addError(errors.New("worker received a job that is not RUNNING"))
					if !signalFree() {
						return
					}
					continue
				}
				if ctx.Err() != nil {
					if !signalFree() {
						return
					}
					continue
				}
				if recorder, ok := store.(AttemptWorkerRecorder); ok {
					owned, err := recorder.RecordAttemptWorker(ctx, current.ID, current.CurrentAttemptID, current.AttemptCount, workerID)
					if err != nil {
						addError(fmt.Errorf("record worker pickup for job %d attempt %d: %w", current.ID, current.AttemptCount, err))
						if !signalFree() {
							return
						}
						continue
					}
					if !owned {
						if !signalFree() {
							return
						}
						continue
					}
				}

				output, err, attemptDuration, stillOwner := runWithLeaseResult(ctx, current, handler, store, timeout, leaseTiming{
					lease: job.LeaseDuration, renewEvery: job.LeaseRenewInterval,
					retryDelay: job.LeaseRenewRetryDelay, callTimeout: time.Second,
				})
				if !stillOwner {
					if !signalFree() {
						return
					}
					continue
				}

				errorName := job.ClassifyError(err)
				var next job.State
				var retryAt *time.Time
				failureReason := "None"
				if err != nil {
					failureReason = err.Error()
				}

				if errorName == job.NoError {
					next = job.Completed
				} else if errorName == job.ErrorPermanent {
					next = job.Failed
				} else if current.AttemptCount > current.RetryLimit {
					next = job.Failed
				} else {
					next = job.Stalled
					delay, policyErr := job.DefaultRetryDelayPolicy().DelayBeforeRetry(current.AttemptCount)
					if policyErr != nil {
						addError(policyErr)
						next = job.Failed
						errorName = job.ErrorPermanent
						failureReason = policyErr.Error()
					} else {
						availableAt := time.Now().UTC().Add(delay)
						retryAt = &availableAt
					}
				}

				result := job.AttemptResult{
					JobID:         current.ID,
					AttemptID:     current.CurrentAttemptID,
					AttemptNumber: current.AttemptCount,
					State:         next,
					Duration:      attemptDuration,
					RetryAt:       retryAt,
					ErrorCategory: errorName,
					FailureReason: failureReason,
				}
				if next == job.Completed {
					result.Output = output
				}
				if updateErr := store.UpdateAttemptOutcome(context.WithoutCancel(ctx), result); updateErr != nil {
					addError(updateErr)
				}
				if !signalFree() {
					return
				}
			}
		}(workerID)
	}
	wg.Wait()
	return errors.Join(updateErrs...)
}

func workerIdentity(number int) string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "unknown-host"
	}
	return fmt.Sprintf("%s/pid-%d/worker-%d", host, os.Getpid(), number)
}

type leaseTiming struct {
	lease       time.Duration
	renewEvery  time.Duration
	retryDelay  time.Duration
	callTimeout time.Duration
}

func runWithLease(ctx context.Context, current *job.Job, handler Handler, store Store, timeout time.Duration, timing leaseTiming) (error, time.Duration, bool) {
	_, err, duration, owned := runWithLeaseResult(ctx, current, func(ctx context.Context, j *job.Job) (*job.Output, error) {
		return nil, handler(ctx, j)
	}, store, timeout, timing)
	return err, duration, owned
}

func runWithLeaseResult(ctx context.Context, current *job.Job, handler ResultHandler, store Store, timeout time.Duration, timing leaseTiming) (*job.Output, error, time.Duration, bool) {
	startedAt := time.Now()
	jobCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type handlerResult struct {
		output *job.Output
		err    error
	}
	done := make(chan handlerResult, 1)
	go func() { output, err := handler(jobCtx, current); done <- handlerResult{output, err} }()
	ticker := time.NewTicker(timing.renewEvery)
	defer ticker.Stop()

	waitForHandler := func(owned bool) (*job.Output, error, time.Duration, bool) {
		cancel()
		result := <-done
		return result.output, result.err, time.Since(startedAt), owned
	}
	for {
		select {
		case result := <-done:
			return result.output, result.err, time.Since(startedAt), true
		case <-ctx.Done():
			return waitForHandler(true)
		case <-ticker.C:
			renewCtx, renewCancel := context.WithTimeout(ctx, timing.callTimeout)
			owned, err := store.RenewLease(renewCtx, current.ID, current.CurrentAttemptID, current.AttemptCount, timing.lease)
			renewCancel()
			if err == nil {
				if !owned {
					return waitForHandler(false)
				}
				continue
			}
			if ctx.Err() != nil {
				return waitForHandler(false)
			}
			retry := time.NewTimer(timing.retryDelay)
			select {
			case <-ctx.Done():
				retry.Stop()
				return waitForHandler(false)
			case <-retry.C:
			}
			renewCtx, renewCancel = context.WithTimeout(ctx, timing.callTimeout)
			owned, retryErr := store.RenewLease(renewCtx, current.ID, current.CurrentAttemptID, current.AttemptCount, timing.lease)
			renewCancel()
			if retryErr != nil || !owned {
				return waitForHandler(false)
			}
		}
	}
}
