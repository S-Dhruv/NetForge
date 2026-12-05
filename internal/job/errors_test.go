package job

import (
	"context"
	"errors"
	"testing"
)

func TestClassifyCancellationAsTemporary(t *testing.T) {
	for name, err := range map[string]error{
		"canceled":             context.Canceled,
		"wrapped cancellation": errors.Join(ErrNetworkTimeout, context.Canceled),
		"deadline":             context.DeadlineExceeded,
	} {
		t.Run(name, func(t *testing.T) {
			if got := ClassifyError(err); got != ErrorTemporary {
				t.Fatalf("ClassifyError(%v) = %q; want %q", err, got, ErrorTemporary)
			}
		})
	}
}
