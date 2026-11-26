package job

import (
	"errors"
	"math/rand"
	"time"
)

// RetryDelayPolicy defines the target wait before retrying a temporary failure.
// Call DelayBeforeRetry only when the failure is temporary and retries remain.
type RetryDelayPolicy struct {
	BaseDelay time.Duration
	MaxDelay  time.Duration
}

// DelayBeforeRetry returns a jittered wait based on the failed attempt number.
// The first two retry waits use BaseDelay; later waits double up to MaxDelay.
// Jitter selects a value from half the target delay through the full target.
func (p RetryDelayPolicy) DelayBeforeRetry(failedAttempt int64) (time.Duration, error) {
	target, err := p.targetDelay(failedAttempt)
	if err != nil {
		return 0, err
	}

	minimum := target / 2
	if minimum == 0 {
		minimum = 1
	}

	span := target - minimum
	if span == 0 {
		return target, nil
	}

	return minimum + time.Duration(rand.Int63n(int64(span)+1)), nil
}

func (p RetryDelayPolicy) targetDelay(failedAttempt int64) (time.Duration, error) {
	if failedAttempt <= 0 {
		return 0, errors.New("failed attempt number must be positive")
	}
	if p.BaseDelay <= 0 {
		return 0, errors.New("base retry delay must be positive")
	}
	if p.MaxDelay < p.BaseDelay {
		return 0, errors.New("maximum retry delay cannot be less than the base delay")
	}

	target := p.BaseDelay
	for attempt := int64(3); attempt <= failedAttempt && target < p.MaxDelay; attempt++ {
		if target > p.MaxDelay/2 {
			target = p.MaxDelay
		} else {
			target *= 2
			if target > p.MaxDelay {
				target = p.MaxDelay
			}
		}
	}
	return target, nil
}
