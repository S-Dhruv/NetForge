package job

import (
	"context"
	"time"
)

type Repository interface {
	FindByID(ctx context.Context, id int64) (*Job, error)
	FindByRunID(ctx context.Context, runId int64) ([]*Job, error)
	CreateJob(ctx context.Context, runId int64, jobType string, payload string, retryLimit int64) (*Job, error)
	UpdateState(ctx context.Context, id int64, next State) error

	CreateRun(ctx context.Context, query string) (*RunTask, error)
	FindRunByID(ctx context.Context, id int64) (*RunTask, error)
	UpdateRunStatus(ctx context.Context, id int64, next State) error

	ClaimJobs(ctx context.Context, numJobs int) ([]*Job, error)
	FindAttemptsByJobID(ctx context.Context, jobID int64) ([]*Attempt, error)
	RenewLease(ctx context.Context, jobID, attemptID, attemptNumber int64, lease time.Duration) (bool, error)
	RecoverExpiredAttempts(ctx context.Context) (int, error)
	NextRetryAt(ctx context.Context) (*time.Time, error)
}
