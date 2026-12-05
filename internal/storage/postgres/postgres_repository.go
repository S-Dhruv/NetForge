package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"netforge/internal/job"
	"time" // pgx driver for database/sql
)

type Repository struct {
	db *sql.DB
}

func New(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func execStmt(ctx context.Context, db *sql.DB, query string, args ...any) (sql.Result, error) {
	stmt, err := db.PrepareContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("prepare stmt: %w", err)
	}
	defer stmt.Close()
	return stmt.ExecContext(ctx, args...)
}

// CreateJob inserts a new job row and returns the created Job.
func (r *Repository) CreateJob(ctx context.Context, runID int64, jobType string, payload string, retryLimit int64) (*job.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if retryLimit < 0 {
		return nil, fmt.Errorf("retry limit cannot be negative")
	}
	now := time.Now().UTC()
	const q = `
		INSERT INTO jobs (id, run_id, job_type, payload, current_state, failure_reason, retry_limit, attempt_count, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`
	// ID generation mirrors the in‑memory repo (Unix nano timestamp)
	id := time.Now().UnixNano()
	_, err := execStmt(ctx, r.db, q,
		id,
		runID,
		jobType,
		payload,
		job.Waiting, // initial state
		"None",      // failure_reason default
		retryLimit,
		int64(0),
		now,
		now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert job: %w", err)
	}
	return &job.Job{
		ID:           id,
		RunID:        runID,
		Type:         jobType,
		Payload:      payload,
		CurrentState: job.Waiting,
		RetryLimit:   retryLimit,
		AttemptCount: 0,
		CreatedAt:    now,
		UpdatedAt:    now,
	}, nil
}

// FindByID returns a Job by its primary key.
func (r *Repository) FindByID(ctx context.Context, id int64) (*job.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT id, run_id, job_type, payload, current_state, failure_reason, retry_limit, attempt_count, consecutive_abandoned_attempts, COALESCE(latest_attempt_duration, 0), retry_at, created_at, updated_at
		FROM jobs
		WHERE id = $1
	`
	row := r.db.QueryRowContext(ctx, q, id)
	var (
		j              job.Job
		stateStr       string
		failureInfo    string
		durationNanos  int64
		abandonedCount int64
		retryAt        sql.NullTime
	)
	if err := row.Scan(
		&j.ID,
		&j.RunID,
		&j.Type,
		&j.Payload,
		&stateStr,
		&failureInfo,
		&j.RetryLimit,
		&j.AttemptCount,
		&abandonedCount,
		&durationNanos,
		&retryAt,
		&j.CreatedAt,
		&j.UpdatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("job %d not found", id)
		}
		return nil, fmt.Errorf("scan job: %w", err)
	}
	st, ok := job.StateFromString(stateStr)
	if !ok {
		return nil, fmt.Errorf("unknown job state %q", stateStr)
	}
	j.CurrentState = st
	j.FailureReason = failureInfo
	j.ConsecutiveAbandonedAttempts = abandonedCount
	j.LatestAttemptDuration = time.Duration(durationNanos)
	if retryAt.Valid {
		retryTime := retryAt.Time
		j.RetryAt = &retryTime
	}
	return &j, nil
}

// FindByRunID returns all jobs belonging to a given run.
func (r *Repository) FindByRunID(ctx context.Context, runID int64) ([]*job.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT id, run_id, job_type, payload, current_state, failure_reason, retry_limit, attempt_count, consecutive_abandoned_attempts, COALESCE(latest_attempt_duration, 0), retry_at, created_at, updated_at
		FROM jobs
		WHERE run_id = $1
		ORDER BY id
	`
	rows, err := r.db.QueryContext(ctx, q, runID)
	if err != nil {
		return nil, fmt.Errorf("query jobs by run: %w", err)
	}
	defer rows.Close()
	var result []*job.Job
	for rows.Next() {
		var (
			j              job.Job
			stateStr       string
			failureInfo    string
			durationNanos  int64
			abandonedCount int64
			retryAt        sql.NullTime
		)
		if err := rows.Scan(
			&j.ID,
			&j.RunID,
			&j.Type,
			&j.Payload,
			&stateStr,
			&failureInfo,
			&j.RetryLimit,
			&j.AttemptCount,
			&abandonedCount,
			&durationNanos,
			&retryAt,
			&j.CreatedAt,
			&j.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan job row: %w", err)
		}
		st, ok := job.StateFromString(stateStr)
		if !ok {
			return nil, fmt.Errorf("unknown job state %q", stateStr)
		}
		j.CurrentState = st
		j.FailureReason = failureInfo
		j.ConsecutiveAbandonedAttempts = abandonedCount
		j.LatestAttemptDuration = time.Duration(durationNanos)
		if retryAt.Valid {
			retryTime := retryAt.Time
			j.RetryAt = &retryTime
		}
		result = append(result, &j)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}
	return result, nil
}

// UpdateState transitions a job to a new state (validity is checked by the domain logic).
func (r *Repository) UpdateState(ctx context.Context, id int64, next job.State) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	const q = `
		UPDATE jobs
		SET current_state = $1, retry_at = NULL, updated_at = $2
		WHERE id = $3
	`
	_, err := execStmt(ctx, r.db, q, next, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("update job state: %w", err)
	}
	return nil
}

// UpdateAttemptOutcome stores the job summary and finishes its current attempt atomically.
func (r *Repository) UpdateAttemptOutcome(ctx context.Context, result job.AttemptResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !job.CanTransition(job.Running, result.State) {
		return fmt.Errorf("invalid attempt outcome state %q", result.State)
	}
	if result.Output != nil && result.State != job.Completed {
		return fmt.Errorf("job output requires a completed outcome")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin attempt outcome transaction: %w", err)
	}
	defer tx.Rollback()

	const lockAttempt = `
		SELECT id FROM job_attempts
		WHERE id = $1 AND job_id = $2 AND attempt_number = $3
		  AND outcome = $4 AND lease_expires_at > clock_timestamp()
		FOR UPDATE
	`
	var lockedID int64
	if err := tx.QueryRowContext(ctx, lockAttempt, result.AttemptID, result.JobID, result.AttemptNumber, job.AttemptInProgress).Scan(&lockedID); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("attempt %d is no longer current for job %d", result.AttemptID, result.JobID)
		}
		return fmt.Errorf("lock current attempt: %w", err)
	}

	const q = `
		UPDATE jobs
		SET current_state = $1, latest_attempt_duration = $2, retry_at = $3,
		    failure_reason = $4, consecutive_abandoned_attempts = 0, updated_at = $5
		WHERE id = $6 AND attempt_count = $7 AND current_state = $8
	`
	res, err := tx.ExecContext(ctx, q,
		result.State,
		int64(result.Duration),
		result.RetryAt,
		result.FailureReason,
		time.Now().UTC(),
		result.JobID,
		result.AttemptNumber,
		job.Running,
	)
	if err != nil {
		return fmt.Errorf("update attempt outcome: %w", err)
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("check job outcome update: %w", err)
	}
	if changed != 1 {
		return fmt.Errorf("attempt %d is no longer current for job %d", result.AttemptID, result.JobID)
	}

	const attemptQuery = `
		UPDATE job_attempts
		SET ended_at = $1, outcome = $2, duration = $3,
		    error_category = $4, failure_reason = $5
		WHERE id = $6 AND job_id = $7 AND attempt_number = $8 AND outcome = $9
	`
	attemptRes, err := tx.ExecContext(ctx, attemptQuery,
		time.Now().UTC(),
		job.AttemptOutcome(result.State),
		int64(result.Duration),
		result.ErrorCategory,
		result.FailureReason,
		result.AttemptID,
		result.JobID,
		result.AttemptNumber,
		job.AttemptInProgress,
	)
	if err != nil {
		return fmt.Errorf("finish job attempt: %w", err)
	}
	changed, err = attemptRes.RowsAffected()
	if err != nil {
		return fmt.Errorf("check attempt completion: %w", err)
	}
	if changed != 1 {
		return fmt.Errorf("attempt %d is no longer in progress", result.AttemptID)
	}
	if result.Output != nil {
		const saveOutput = `
			INSERT INTO job_outputs (job_id, attempt_id, format, raw, text_output)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (job_id) DO NOTHING
		`
		outputRes, err := tx.ExecContext(ctx, saveOutput, result.JobID, result.AttemptID,
			result.Output.Format, result.Output.Raw, result.Output.Text)
		if err != nil {
			return fmt.Errorf("save job output: %w", err)
		}
		changed, err := outputRes.RowsAffected()
		if err != nil || changed != 1 {
			return fmt.Errorf("job %d already has an output", result.JobID)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit attempt outcome: %w", err)
	}
	return nil
}

// FindOutput returns only a result whose job has reached COMPLETED.
func (r *Repository) FindOutput(ctx context.Context, jobID int64) (*job.Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT o.format, o.raw, o.text_output
		FROM job_outputs o JOIN jobs j ON j.id = o.job_id
		WHERE o.job_id = $1 AND j.current_state = $2
	`
	var output job.Output
	if err := r.db.QueryRowContext(ctx, q, jobID, job.Completed).Scan(&output.Format, &output.Raw, &output.Text); err != nil {
		return nil, fmt.Errorf("find completed output for job %d: %w", jobID, err)
	}
	return &output, nil
}

// FindAttemptsByJobID returns a job's attempt history in claim order.
func (r *Repository) FindAttemptsByJobID(ctx context.Context, jobID int64) ([]*job.Attempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT id, job_id, attempt_number, worker_id, started_at, last_heartbeat_at, lease_expires_at, ended_at, recovered_at, outcome,
		       duration, error_category, failure_reason
		FROM job_attempts
		WHERE job_id = $1
		ORDER BY attempt_number
	`
	rows, err := r.db.QueryContext(ctx, q, jobID)
	if err != nil {
		return nil, fmt.Errorf("query attempts for job %d: %w", jobID, err)
	}
	defer rows.Close()

	attempts := make([]*job.Attempt, 0)
	for rows.Next() {
		var (
			current       job.Attempt
			lastHeartbeat time.Time
			leaseExpires  time.Time
			endedAt       sql.NullTime
			recoveredAt   sql.NullTime
			durationNanos sql.NullInt64
			outcome       string
			errorCategory string
		)
		if err := rows.Scan(
			&current.ID,
			&current.JobID,
			&current.AttemptNumber,
			&current.WorkerID,
			&current.StartedAt,
			&lastHeartbeat,
			&leaseExpires,
			&endedAt,
			&recoveredAt,
			&outcome,
			&durationNanos,
			&errorCategory,
			&current.FailureReason,
		); err != nil {
			return nil, fmt.Errorf("scan job attempt: %w", err)
		}
		current.Outcome = job.AttemptOutcome(outcome)
		current.LastHeartbeatAt = lastHeartbeat
		current.LeaseExpiresAt = leaseExpires
		current.ErrorCategory = job.ErrorCategory(errorCategory)
		if endedAt.Valid {
			value := endedAt.Time
			current.EndedAt = &value
		}
		if recoveredAt.Valid {
			value := recoveredAt.Time
			current.RecoveredAt = &value
		}
		if durationNanos.Valid {
			current.Duration = time.Duration(durationNanos.Int64)
			current.DurationKnown = true
		}
		attempts = append(attempts, &current)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read job attempts: %w", err)
	}
	return attempts, nil
}

// RecordAttemptWorker records which process worker picked up a claimed attempt.
func (r *Repository) RecordAttemptWorker(ctx context.Context, jobID, attemptID, attemptNumber int64, workerID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	const q = `
		UPDATE job_attempts a
		SET worker_id = $4
		FROM jobs j
		WHERE a.id = $2 AND a.job_id = $1 AND a.attempt_number = $3
		  AND a.outcome = $5 AND a.lease_expires_at > clock_timestamp()
		  AND j.id = a.job_id AND j.current_state = $6 AND j.attempt_count = a.attempt_number
	`
	res, err := r.db.ExecContext(ctx, q, jobID, attemptID, attemptNumber, workerID, job.AttemptInProgress, job.Running)
	if err != nil {
		return false, fmt.Errorf("record worker for attempt %d: %w", attemptID, err)
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check recorded attempt worker: %w", err)
	}
	return changed == 1, nil
}

// NextRetryAt returns the earliest retry time or active lease expiry.
func (r *Repository) NextRetryAt(ctx context.Context) (*time.Time, error) {
	return r.nextRetryAt(ctx, 0)
}

func (r *Repository) NextRetryAtForRun(ctx context.Context, runID int64) (*time.Time, error) {
	return r.nextRetryAt(ctx, runID)
}

func (r *Repository) nextRetryAt(ctx context.Context, runID int64) (*time.Time, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT MIN(wake_at)
		FROM (
			SELECT retry_at AS wake_at FROM jobs WHERE current_state = $1 AND retry_at IS NOT NULL AND ($4::bigint = 0 OR run_id = $4)
			UNION ALL
			SELECT a.lease_expires_at AS wake_at
			FROM job_attempts a
			JOIN jobs j ON j.id = a.job_id
			WHERE a.outcome = $2 AND j.current_state = $3 AND j.attempt_count = a.attempt_number AND ($4::bigint = 0 OR j.run_id = $4)
		) pending
	`
	var retryAt sql.NullTime
	if err := r.db.QueryRowContext(ctx, q, job.Stalled, job.AttemptInProgress, job.Running, runID).Scan(&retryAt); err != nil {
		return nil, fmt.Errorf("find next claim event: %w", err)
	}
	if !retryAt.Valid {
		return nil, nil
	}
	next := retryAt.Time
	return &next, nil
}

// RenewLease extends a live attempt's lease only while its job ownership matches.
func (r *Repository) RenewLease(ctx context.Context, jobID, attemptID, attemptNumber int64, lease time.Duration) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	const q = `
		UPDATE job_attempts a
		SET last_heartbeat_at = clock_timestamp(),
		    lease_expires_at = clock_timestamp() + ($1 * INTERVAL '1 second')
		WHERE a.id = $2 AND a.job_id = $3 AND a.attempt_number = $4
		  AND a.outcome = $5 AND a.lease_expires_at > clock_timestamp()
		  AND EXISTS (
		      SELECT 1 FROM jobs j
		      WHERE j.id = a.job_id AND j.current_state = $6
		        AND j.attempt_count = a.attempt_number
		  )
	`
	res, err := r.db.ExecContext(ctx, q, lease.Seconds(), attemptID, jobID, attemptNumber, job.AttemptInProgress, job.Running)
	if err != nil {
		return false, fmt.Errorf("renew job attempt lease: %w", err)
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("check lease renewal: %w", err)
	}
	return changed == 1, nil
}

// RecoverExpiredAttempts atomically closes expired attempts and updates their jobs.
func (r *Repository) RecoverExpiredAttempts(ctx context.Context) (int, error) {
	return r.recoverExpiredAttempts(ctx, 0)
}

func (r *Repository) RecoverExpiredAttemptsForRun(ctx context.Context, runID int64) (int, error) {
	return r.recoverExpiredAttempts(ctx, runID)
}

func (r *Repository) recoverExpiredAttempts(ctx context.Context, runID int64) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin expired-attempt recovery: %w", err)
	}
	defer tx.Rollback()

	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return 0, fmt.Errorf("read recovery time: %w", err)
	}
	const selectExpired = `
		SELECT a.id, a.job_id, a.attempt_number, a.started_at,
		       j.retry_limit, j.consecutive_abandoned_attempts
		FROM job_attempts a
		JOIN jobs j ON j.id = a.job_id
		WHERE a.outcome = $1 AND a.lease_expires_at <= $2
		  AND j.current_state = $3 AND j.attempt_count = a.attempt_number
		  AND ($4::bigint = 0 OR j.run_id = $4)
		ORDER BY a.lease_expires_at, a.id
		FOR UPDATE OF a SKIP LOCKED
	`
	rows, err := tx.QueryContext(ctx, selectExpired, job.AttemptInProgress, now, job.Running, runID)
	if err != nil {
		return 0, fmt.Errorf("select expired attempts: %w", err)
	}
	type expiredAttempt struct {
		id, jobID, number, retryLimit, abandonedCount int64
		startedAt                                     time.Time
	}
	var expired []expiredAttempt
	for rows.Next() {
		var current expiredAttempt
		if err := rows.Scan(&current.id, &current.jobID, &current.number, &current.startedAt, &current.retryLimit, &current.abandonedCount); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan expired attempt: %w", err)
		}
		expired = append(expired, current)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("read expired attempts: %w", err)
	}
	if err := rows.Close(); err != nil {
		return 0, fmt.Errorf("close expired-attempt rows: %w", err)
	}

	for _, current := range expired {
		abandonedCount := current.abandonedCount + 1
		failureReason := "lease expired before attempt completed"
		nextState := job.Stalled
		var retryAt any
		if abandonedCount >= job.MaxConsecutiveAbandonments || current.number > current.retryLimit {
			nextState = job.Failed
			if abandonedCount >= job.MaxConsecutiveAbandonments {
				failureReason += "; three consecutive attempts were abandoned; human review required"
			} else {
				failureReason += "; retry limit exhausted"
			}
		} else {
			delay, err := job.DefaultRetryDelayPolicy().DelayBeforeRetry(current.number)
			if err != nil {
				return 0, fmt.Errorf("calculate recovery retry delay for job %d: %w", current.jobID, err)
			}
			retryAt = now.Add(delay)
		}
		const finishAttempt = `
			UPDATE job_attempts
			SET recovered_at = $1, outcome = $2,
			    error_category = $3, failure_reason = $4
			WHERE id = $5 AND outcome = $6
		`
		attemptRes, err := tx.ExecContext(ctx, finishAttempt, now, job.AttemptAbandoned, job.ErrorTemporary, failureReason, current.id, job.AttemptInProgress)
		if err != nil {
			return 0, fmt.Errorf("mark attempt %d abandoned: %w", current.id, err)
		}
		changed, err := attemptRes.RowsAffected()
		if err != nil || changed != 1 {
			if err != nil {
				return 0, fmt.Errorf("check abandoned attempt update: %w", err)
			}
			return 0, fmt.Errorf("attempt %d was no longer in progress", current.id)
		}
		const updateJob = `
			UPDATE jobs
			SET current_state = $1, retry_at = $2, failure_reason = $3,
			    consecutive_abandoned_attempts = $4, updated_at = $5
			WHERE id = $6 AND current_state = $7 AND attempt_count = $8
		`
		jobRes, err := tx.ExecContext(ctx, updateJob, nextState, retryAt, failureReason, abandonedCount, now, current.jobID, job.Running, current.number)
		if err != nil {
			return 0, fmt.Errorf("update recovered job %d: %w", current.jobID, err)
		}
		changed, err = jobRes.RowsAffected()
		if err != nil || changed != 1 {
			if err != nil {
				return 0, fmt.Errorf("check recovered job update: %w", err)
			}
			return 0, fmt.Errorf("job %d was no longer running at attempt %d", current.jobID, current.number)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit expired-attempt recovery: %w", err)
	}
	return len(expired), nil
}

// CreateRun inserts a new run row and returns the created RunTask.
func (r *Repository) CreateRun(ctx context.Context, query string) (*job.RunTask, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if query == "" {
		return nil, fmt.Errorf("query cannot be empty")
	}
	now := time.Now().UTC()
	const q = `
		INSERT INTO runs (id, query, max_jobs, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6)
	`
	id := time.Now().UnixNano()
	_, err := execStmt(ctx, r.db, q,
		id,
		query,
		6,           // default max_jobs (matching InitialiseRun)
		job.Waiting, // initial status
		now,
		now,
	)
	if err != nil {
		return nil, fmt.Errorf("insert run: %w", err)
	}
	return &job.RunTask{
		ID:        id,
		Query:     query,
		MaxJobs:   6,
		Status:    job.Waiting,
		CreatedAt: now,
		UpdatedAt: now,
	}, nil
}

// FindRunByID fetches a run by its primary key.
func (r *Repository) FindRunByID(ctx context.Context, id int64) (*job.RunTask, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	const q = `
		SELECT id, query, max_jobs, status, created_at, updated_at
		FROM runs
		WHERE id = $1
	`
	row := r.db.QueryRowContext(ctx, q, id)
	var (
		rt        = job.RunTask{Status: job.Waiting}
		statusStr string
	)
	if err := row.Scan(
		&rt.ID,
		&rt.Query,
		&rt.MaxJobs,
		&statusStr,
		&rt.CreatedAt,
		&rt.UpdatedAt,
	); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("run %d not found", id)
		}
		return nil, fmt.Errorf("scan run: %w", err)
	}
	if status, ok := job.StateFromString(statusStr); ok {
		rt.Status = status
	}

	return &rt, nil
}

// UpdateRunStatus updates the status column of a run.
func (r *Repository) UpdateRunStatus(ctx context.Context, id int64, next job.State) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	const q = `
		UPDATE runs
		SET status = $1, updated_at = $2
		WHERE id = $3
	`
	_, err := execStmt(ctx, r.db, q, next, time.Now().UTC(), id)
	if err != nil {
		return fmt.Errorf("update run status: %w", err)
	}
	return nil
}

// ClaimJobs atomically marks up to numberOfJobs eligible rows as RUNNING and returns them.
func (r *Repository) ClaimJobs(ctx context.Context, numberOfJobs int) ([]*job.Job, error) {
	return r.claimJobs(ctx, numberOfJobs, 0)
}

func (r *Repository) ClaimJobsForRun(ctx context.Context, numberOfJobs int, runID int64) ([]*job.Job, error) {
	return r.claimJobs(ctx, numberOfJobs, runID)
}

func (r *Repository) claimJobs(ctx context.Context, numberOfJobs int, runID int64) ([]*job.Job, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if numberOfJobs <= 0 {
		return nil, nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin claim transaction: %w", err)
	}
	defer tx.Rollback()

	var now time.Time
	if err := tx.QueryRowContext(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return nil, fmt.Errorf("read claim time: %w", err)
	}
	const q = `
		UPDATE jobs
		SET current_state = $2, attempt_count = attempt_count + 1, retry_at = NULL, updated_at = $3
		WHERE id IN (
			SELECT id
			FROM jobs
			WHERE (current_state = $4 OR (current_state = $5 AND (retry_at IS NULL OR retry_at <= $3)))
			  AND ($6::bigint = 0 OR run_id = $6)
			ORDER BY id
			FOR UPDATE SKIP LOCKED
			LIMIT $1
		)
		RETURNING id, run_id, job_type, payload, current_state, failure_reason, retry_limit, attempt_count, consecutive_abandoned_attempts, COALESCE(latest_attempt_duration, 0), retry_at, created_at, updated_at
	`
	rows, err := tx.QueryContext(ctx, q,
		numberOfJobs,
		job.Running,
		now,
		job.Waiting,
		job.Stalled,
		runID,
	)
	if err != nil {
		return nil, fmt.Errorf("claim jobs: %w", err)
	}
	var claimed []*job.Job
	for rows.Next() {
		var (
			j              job.Job
			stateStr       string
			failureInfo    string
			durationNanos  int64
			abandonedCount int64
			retryAt        sql.NullTime
		)
		if err := rows.Scan(
			&j.ID,
			&j.RunID,
			&j.Type,
			&j.Payload,
			&stateStr,
			&failureInfo,
			&j.RetryLimit,
			&j.AttemptCount,
			&abandonedCount,
			&durationNanos,
			&retryAt,
			&j.CreatedAt,
			&j.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan claimed job: %w", err)
		}
		st, ok := job.StateFromString(stateStr)
		if !ok {
			return nil, fmt.Errorf("unknown job state %q", stateStr)
		}
		j.CurrentState = st
		j.FailureReason = failureInfo
		j.ConsecutiveAbandonedAttempts = abandonedCount
		j.LatestAttemptDuration = time.Duration(durationNanos)
		if retryAt.Valid {
			retryTime := retryAt.Time
			j.RetryAt = &retryTime
		}
		claimed = append(claimed, &j)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("claim jobs rows: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close claimed job rows: %w", err)
	}

	const insertAttempt = `
		INSERT INTO job_attempts (job_id, attempt_number, started_at, last_heartbeat_at, lease_expires_at, outcome)
		VALUES ($1, $2, $3, $3, $4, $5)
		RETURNING id
	`
	for _, current := range claimed {
		if err := tx.QueryRowContext(ctx, insertAttempt,
			current.ID,
			current.AttemptCount,
			now,
			now.Add(job.LeaseDuration),
			job.AttemptInProgress,
		).Scan(&current.CurrentAttemptID); err != nil {
			return nil, fmt.Errorf("record start for job %d attempt %d: %w", current.ID, current.AttemptCount, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit job claims: %w", err)
	}
	return claimed, nil
}
