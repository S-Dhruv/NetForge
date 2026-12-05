package worker

import (
	"context"
	"errors"
	"testing"
	"time"

	"netforge/internal/job"
)

func TestResultOnlyPersistsForCompletedJob(t *testing.T) {
	ctx := context.Background()
	repo := job.NewMemoryRepository()
	success, err := repo.CreateJob(ctx, 1, "ocr", "success", 0)
	if err != nil {
		t.Fatal(err)
	}
	failure, err := repo.CreateJob(ctx, 1, "ocr", "failure", 0)
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := repo.ClaimJobs(ctx, 2)
	if err != nil {
		t.Fatal(err)
	}
	jobs := make(chan *job.Job, 2)
	for _, j := range claimed {
		jobs <- j
	}
	close(jobs)
	err = RunWorkersWithResult(ctx, 2, jobs, func(_ context.Context, j *job.Job) (*job.Output, error) {
		if j.ID == failure.ID {
			return &job.Output{Format: "text", Raw: []byte("discard"), Text: "discard"}, errors.New("OCR failed")
		}
		return &job.Output{Format: "text", Raw: []byte("good"), Text: "good"}, nil
	}, repo, nil, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	got, err := repo.FindOutput(ctx, success.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "good" {
		t.Fatalf("saved text %q", got.Text)
	}
	if _, err := repo.FindOutput(ctx, failure.ID); err == nil {
		t.Fatal("failed job exposed output")
	}
	state, err := repo.FindByID(ctx, failure.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.CurrentState != job.Failed {
		t.Fatalf("failure state %s", state.CurrentState)
	}
}
