package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/job"
	"netforge/internal/storage/postgres"
	"netforge/internal/worker"
)

func NewPostgresRepo() (*postgres.Repository, *sql.DB, error) {
	dsn := os.Getenv("DATABASE_URL")
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("connect to database: %w", err)
	}
	return postgres.New(db), db, nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Println("\nNetForge")
		fmt.Println("1. Find job details")
		fmt.Println("2. Run demo tests")
		fmt.Println("0. Exit")
		fmt.Print("Choose an option: ")

		choice, err := readLine(reader)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			fmt.Printf("Could not read menu choice: %v\n", err)
			return
		}

		var operation func(context.Context) error
		switch choice {
		case "1":
			operation = func(ctx context.Context) error {
				repo, db, err := NewPostgresRepo()
				if err != nil {
					return err
				}
				defer db.Close()
				return findJobDetails(ctx, reader, repo)
			}
		case "2":
			operation = func(ctx context.Context) error {
				repo, db, err := NewPostgresRepo()
				if err != nil {
					return err
				}
				defer db.Close()
				return runDemo(ctx, repo)
			}
		case "0":
			fmt.Println("Goodbye.")
			return
		default:
			fmt.Println("Please choose 1, 2, or 0.")
			continue
		}

		if err := operation(ctx); err != nil {
			fmt.Printf("Operation failed: %v\n", err)
		}
		if ctx.Err() != nil {
			fmt.Println("Shutdown signal received.")
			return
		}
	}
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && len(line) == 0 {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func findJobDetails(ctx context.Context, reader *bufio.Reader, repo *postgres.Repository) error {
	fmt.Print("Enter job ID: ")
	input, err := readLine(reader)
	if err != nil {
		return fmt.Errorf("could not read job ID: %w", err)
	}
	jobID, err := strconv.ParseInt(input, 10, 64)
	if err != nil || jobID <= 0 {
		return errors.New("job ID must be a positive whole number")
	}

	current, err := repo.FindByID(ctx, jobID)
	if err != nil {
		return fmt.Errorf("could not find job %d: %w", jobID, err)
	}
	attempts, err := repo.FindAttemptsByJobID(ctx, jobID)
	if err != nil {
		return fmt.Errorf("could not read attempt history for job %d: %w", jobID, err)
	}
	hasCompletedAttempt := false
	for _, attempt := range attempts {
		if attempt.EndedAt != nil {
			hasCompletedAttempt = true
			break
		}
	}

	fmt.Printf("\nJob %d\n", current.ID)
	fmt.Printf("Run: %d\n", current.RunID)
	fmt.Printf("Type: %s\n", current.Type)
	fmt.Printf("State: %s\n", current.CurrentState)
	fmt.Printf("Attempts: %d of at most %d\n", current.AttemptCount, current.RetryLimit+1)
	if hasCompletedAttempt {
		fmt.Printf("Last completed attempt duration: %s\n", current.LatestAttemptDuration)
	}
	if current.FailureReason != "None" {
		fmt.Printf("Failure reason: %s\n", current.FailureReason)
	}
	if current.RetryAt != nil {
		fmt.Printf("Next retry eligible: %s\n", current.RetryAt.Format(time.RFC3339))
	}
	for _, attempt := range attempts {
		fmt.Printf("\nAttempt %d: %s\n", attempt.AttemptNumber, attempt.Outcome)
		fmt.Printf("  Started: %s\n", attempt.StartedAt.Format(time.RFC3339))
		fmt.Printf("  Last confirmed alive: %s\n", attempt.LastHeartbeatAt.Format(time.RFC3339))
		fmt.Printf("  Lease expires: %s\n", attempt.LeaseExpiresAt.Format(time.RFC3339))
		if attempt.EndedAt != nil {
			fmt.Printf("  Ended: %s\n", attempt.EndedAt.Format(time.RFC3339))
		}
		if attempt.RecoveredAt != nil {
			fmt.Printf("  Abandonment detected: %s\n", attempt.RecoveredAt.Format(time.RFC3339))
			fmt.Printf("  Elapsed by last heartbeat: %s\n", attempt.LastHeartbeatAt.Sub(attempt.StartedAt))
		}
		if attempt.DurationKnown {
			fmt.Printf("  Duration: %s\n", attempt.Duration)
		}
		if attempt.FailureReason != "None" {
			fmt.Printf("  Failure reason: %s\n", attempt.FailureReason)
		}
	}
	fmt.Printf("Created: %s\n", current.CreatedAt.Format(time.RFC3339))
	fmt.Printf("Updated: %s\n", current.UpdatedAt.Format(time.RFC3339))
	return nil
}

func runDemo(ctx context.Context, repo *postgres.Repository) error {
	for range 3 {
		run, err := repo.CreateRun(ctx, "SELECT * from example")
		if err != nil {
			return fmt.Errorf("create demo run: %w", err)
		}
		created, err := repo.CreateJob(ctx, run.ID, "test-job-context", "payload-jargon", 5)
		if err != nil {
			return fmt.Errorf("create demo job: %w", err)
		}
		fmt.Printf("Created job %d for run %d\n", created.ID, run.ID)
	}

	if err := worker.PoolFunction(ctx, 3, handler, repo, 3*time.Second); err != nil {
		return fmt.Errorf("run worker pool: %w", err)
	}
	fmt.Println("Demo worker pool finished.")
	return nil
}

func handler(ctx context.Context, j *job.Job) error {
	select {
	case <-ctx.Done():
		return job.ErrNetworkTimeout
	case <-time.After(5 * time.Second):
		return nil
	}
}
