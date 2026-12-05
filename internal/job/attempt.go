package job

import "time"

const (
	LeaseDuration                    = 15 * time.Second
	LeaseRenewInterval               = 5 * time.Second
	LeaseRenewRetryDelay             = 100 * time.Millisecond
	MaxConsecutiveAbandonments int64 = 3
)

type AttemptOutcome string

const (
	AttemptInProgress AttemptOutcome = "IN_PROGRESS"
	AttemptAbandoned  AttemptOutcome = "ABANDONED"
)

type Attempt struct {
	ID              int64
	JobID           int64
	AttemptNumber   int64
	WorkerID        string
	StartedAt       time.Time
	LastHeartbeatAt time.Time
	LeaseExpiresAt  time.Time
	EndedAt         *time.Time
	RecoveredAt     *time.Time
	Outcome         AttemptOutcome
	Duration        time.Duration
	DurationKnown   bool
	ErrorCategory   ErrorCategory
	FailureReason   string
}

// DefaultRetryDelayPolicy returns the first-version retry schedule.
func DefaultRetryDelayPolicy() RetryDelayPolicy {
	return RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}
}

type AttemptResult struct {
	JobID         int64
	AttemptID     int64
	AttemptNumber int64
	State         State
	Duration      time.Duration
	RetryAt       *time.Time
	ErrorCategory ErrorCategory
	FailureReason string
	Output        *Output
}

// Output is an opaque job result plus its text representation for evaluation.
// It is only persisted for a successful terminal attempt.
type Output struct {
	Format string
	Raw    []byte
	Text   string
}
