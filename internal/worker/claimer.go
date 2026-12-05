package worker

import (
	"context"
	"errors"
	"time"

	"netforge/internal/job"
)

type ClaimStore interface {
	Store
	ClaimJobs(ctx context.Context, numJobs int) ([]*job.Job, error)
	NextRetryAt(ctx context.Context) (*time.Time, error)
	RecoverExpiredAttempts(ctx context.Context) (int, error)
}

// ClaimStore is the repository surface the pool needs. RunWorkers still sees only Store.

func PoolFunction(ctx context.Context, n int, handler Handler, repo ClaimStore, timeout time.Duration) error {
	return PoolWithResult(ctx, n, func(ctx context.Context, j *job.Job) (*job.Output, error) {
		return nil, handler(ctx, j)
	}, repo, timeout)
}

func PoolWithResult(ctx context.Context, n int, handler ResultHandler, repo ClaimStore, timeout time.Duration) error {
	if n <= 0 {
		return errors.New("worker count must be positive")
	}

	jobs := make(chan *job.Job)
	free := make(chan struct{}, n)
	errCh := make(chan error, 1)
	go func() {
		errCh <- RunWorkersWithResult(ctx, n, jobs, handler, repo, free, timeout)
	}()

	slots := n
	inFlight := 0
	for {
		if err := ctx.Err(); err != nil {
			close(jobs)
			return errors.Join(err, <-errCh)
		}
		if _, err := repo.RecoverExpiredAttempts(ctx); err != nil {
			close(jobs)
			return errors.Join(err, <-errCh)
		}
		if slots == 0 {
			select {
			case <-ctx.Done():
				close(jobs)
				return errors.Join(ctx.Err(), <-errCh)
			case <-free:
				slots++
				inFlight--
			}
			continue
		}

		claimed, err := repo.ClaimJobs(ctx, slots)
		if err != nil {
			close(jobs)
			return errors.Join(err, <-errCh)
		}
		if len(claimed) == 0 {
			if inFlight == 0 {
				nextRetryAt, err := repo.NextRetryAt(ctx)
				if err != nil {
					close(jobs)
					return errors.Join(err, <-errCh)
				}
				if nextRetryAt == nil {
					close(jobs)
					return <-errCh
				}

				wait := time.Until(*nextRetryAt)
				if wait <= 0 {
					// A due job may briefly be locked by another claimer.
					wait = 100 * time.Millisecond
				}
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					close(jobs)
					return errors.Join(ctx.Err(), <-errCh)
				case <-timer.C:
				}
				continue
			}
			slots = 0
			continue
		}

		for _, current := range claimed {
			select {
			case <-ctx.Done():
				close(jobs)
				return errors.Join(ctx.Err(), <-errCh)
			case jobs <- current:
				slots--
				inFlight++
			}
		}
	}
}
