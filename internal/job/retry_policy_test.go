package job

import (
	"fmt"
	"testing"
	"time"
)

func TestRetryDelayPolicy_TargetsForSixJobs(t *testing.T) {
	policy := RetryDelayPolicy{
		BaseDelay: time.Second,
		MaxDelay:  4 * time.Second,
	}
	wantTargets := []time.Duration{
		time.Second,
		time.Second,
		2 * time.Second,
		4 * time.Second,
		4 * time.Second,
		4 * time.Second,
	}

	for i, retryLimit := range []int64{1, 2, 3, 4, 5, 6} {
		current := NewJob(1, "retry-policy-test", "payload", retryLimit)
		want := wantTargets[i]
		t.Run(fmt.Sprintf("job_%d_retry_limit_%d", i+1, retryLimit), func(t *testing.T) {
			t.Logf("step 1: calculate target delay for failed attempt %d; want %s", retryLimit, want)
			target, err := policy.targetDelay(current.RetryLimit)
			if err != nil {
				t.Fatalf("targetDelay(%d) returned error: %v", current.RetryLimit, err)
			}

			t.Logf("step 2: actual target=%s; matches expected=%t", target, target == want)
			if target != want {
				t.Errorf("target delay for retry limit %d = %s, want %s", current.RetryLimit, target, want)
			}
		})
	}
}

func TestRetryDelayPolicy_TargetDelayBranchEdges(t *testing.T) {
	tests := []struct {
		name          string
		policy        RetryDelayPolicy
		failedAttempt int64
		want          time.Duration
		wantErr       bool
	}{
		{name: "failed attempt zero", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 0, wantErr: true},
		{name: "base delay zero", policy: RetryDelayPolicy{MaxDelay: time.Second}, failedAttempt: 1, wantErr: true},
		{name: "base delay negative", policy: RetryDelayPolicy{BaseDelay: -time.Second, MaxDelay: time.Second}, failedAttempt: 1, wantErr: true},
		{name: "maximum below base", policy: RetryDelayPolicy{BaseDelay: 2 * time.Second, MaxDelay: time.Second}, failedAttempt: 1, wantErr: true},
		{name: "attempt one below threshold", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 1, want: time.Second},
		{name: "attempt two below threshold", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 2, want: time.Second},
		{name: "attempt three doubles", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 3, want: 2 * time.Second},
		{name: "doubling would exceed cap", policy: RetryDelayPolicy{BaseDelay: 3 * time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 3, want: 4 * time.Second},
		{name: "attempt four reaches cap", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 4, want: 4 * time.Second},
		{name: "large attempt remains capped", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: 4 * time.Second}, failedAttempt: 100, want: 4 * time.Second},
		{name: "cap equals base", policy: RetryDelayPolicy{BaseDelay: time.Second, MaxDelay: time.Second}, failedAttempt: 100, want: time.Second},
	}
	for _, test := range tests {
		current := test
		t.Run(current.name, func(t *testing.T) {
			t.Logf("step 1: targetDelay(failedAttempt=%d, base=%s, cap=%s)", current.failedAttempt, current.policy.BaseDelay, current.policy.MaxDelay)
			got, err := current.policy.targetDelay(current.failedAttempt)
			t.Logf("step 2: got target=%s error=%v; want target=%s error=%t", got, err, current.want, current.wantErr)
			if current.wantErr {
				if err == nil {
					t.Errorf("outcome mismatch: got no error, want validation error")
				} else if got != 0 {
					t.Errorf("outcome mismatch: got target %s with error, want zero target", got)
				} else {
					t.Log("invalid input returned zero target and error; matches=true")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected targetDelay error: %v", err)
			}
			if got != current.want {
				t.Errorf("outcome mismatch: target=%s, want %s", got, current.want)
				return
			}
			t.Log("outcome matches expected target")
		})
	}
}

func TestRetryDelayPolicy_JitterStaysWithinBounds(t *testing.T) {
	policy := RetryDelayPolicy{
		BaseDelay: time.Second,
		MaxDelay:  4 * time.Second,
	}

	for failedAttempt := int64(1); failedAttempt <= 6; failedAttempt++ {
		attempt := failedAttempt
		t.Run(fmt.Sprintf("failed_attempt_%d", attempt), func(t *testing.T) {
			target, err := policy.targetDelay(attempt)
			if err != nil {
				t.Fatalf("targetDelay(%d) returned error: %v", attempt, err)
			}

			minimum := target / 2
			if minimum == 0 {
				minimum = 1
			}

			var sample time.Duration
			for i := 0; i < 25; i++ {
				delay, err := policy.DelayBeforeRetry(attempt)
				if err != nil {
					t.Fatalf("DelayBeforeRetry(%d) returned error: %v", attempt, err)
				}
				if delay < minimum || delay > target {
					t.Fatalf("jittered delay %s outside [%s, %s]", delay, minimum, target)
				}
				sample = delay
			}

			t.Logf("failed-attempt=%d target=%s allowed-range=[%s, %s] sample=%s", attempt, target, minimum, target, sample)
			t.Log("jitter samples remained within the expected nonzero bounds; matches=true")
		})
	}
}

func TestRetryDelayPolicy_InvalidInputs(t *testing.T) {
	validPolicy := RetryDelayPolicy{
		BaseDelay: time.Second,
		MaxDelay:  4 * time.Second,
	}
	tests := []struct {
		name          string
		policy        RetryDelayPolicy
		failedAttempt int64
	}{
		{name: "zero_failed_attempt", policy: validPolicy, failedAttempt: 0},
		{name: "negative_failed_attempt", policy: validPolicy, failedAttempt: -1},
		{name: "zero_base_delay", policy: RetryDelayPolicy{MaxDelay: time.Second}, failedAttempt: 1},
		{name: "negative_base_delay", policy: RetryDelayPolicy{BaseDelay: -time.Second, MaxDelay: time.Second}, failedAttempt: 1},
		{name: "maximum_below_base", policy: RetryDelayPolicy{BaseDelay: 2 * time.Second, MaxDelay: time.Second}, failedAttempt: 1},
	}

	for _, test := range tests {
		current := test
		t.Run(current.name, func(t *testing.T) {
			delay, err := current.policy.DelayBeforeRetry(current.failedAttempt)
			matches := err != nil && delay == 0
			t.Logf("failed-attempt=%d policy=%+v actual-delay=%s actual-error=%v; expected zero delay and an error; matches=%t", current.failedAttempt, current.policy, delay, err, matches)
			if err == nil {
				t.Fatal("expected invalid input to return an error")
			}
			if delay != 0 {
				t.Errorf("invalid input returned delay %s, want 0", delay)
			}
		})
	}
}

func TestRetryDelayPolicy_OneNanosecondBaseAndCap(t *testing.T) {
	policy := RetryDelayPolicy{
		BaseDelay: time.Nanosecond,
		MaxDelay:  time.Nanosecond,
	}

	delay, err := policy.DelayBeforeRetry(1)
	matches := err == nil && delay == time.Nanosecond
	t.Logf("failed-attempt=1 base=%s cap=%s actual-delay=%s error=%v; expected %s without error; matches=%t", policy.BaseDelay, policy.MaxDelay, delay, err, time.Nanosecond, matches)
	if err != nil {
		t.Fatalf("DelayBeforeRetry returned error: %v", err)
	}
	if delay != time.Nanosecond {
		t.Errorf("delay = %s, want %s", delay, time.Nanosecond)
	}
}
