package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"netforge/internal/job"
)

type OCRBenchmark struct {
	RunID               int64
	InputName           string
	InputPNG            []byte
	InputSHA256         string
	Reference           string
	ReferenceSHA256     string
	ReferenceReviewJSON []byte
	DatalabMode         string
}

// CreateOCRBenchmark accepts the input, inference jobs, and optional reference job atomically.
func (r *Repository) CreateOCRBenchmark(ctx context.Context, inputName string, png []byte, sha256, reference, referenceSHA256 string, referenceReviewJSON []byte, mode string) (int64, error) {
	return r.CreateOCRBenchmarkWithID(ctx, time.Now().UTC().UnixNano(), inputName, png, sha256, reference, referenceSHA256, referenceReviewJSON, mode)
}

// CreateOCRBenchmarkWithID lets a batch persist its run ID before submitting work.
func (r *Repository) CreateOCRBenchmarkWithID(ctx context.Context, runID int64, inputName string, png []byte, sha256, reference, referenceSHA256 string, referenceReviewJSON []byte, mode string) (int64, error) {
	if runID <= 0 {
		return 0, fmt.Errorf("OCR benchmark requires a positive run ID")
	}
	if len(png) == 0 || inputName == "" {
		return 0, fmt.Errorf("OCR benchmark requires input bytes and name")
	}
	if strings.TrimSpace(reference) != "" && strings.TrimSpace(referenceSHA256) == "" {
		return 0, fmt.Errorf("referenced OCR run requires a frozen reference SHA-256")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin OCR benchmark: %w", err)
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	engines := []string{"ocr/docling-rapidocr", "ocr/datalab-convert"}
	if strings.EqualFold(filepath.Ext(inputName), ".txt") {
		engines = []string{"ocr/docling-rapidocr"}
	}
	maxJobs := len(engines)
	if strings.TrimSpace(reference) != "" {
		maxJobs++
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO runs (id, query, max_jobs, status, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$5)`, runID, "ocr-benchmark", maxJobs, job.Waiting, now)
	if err != nil {
		return 0, fmt.Errorf("create OCR run: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ocr_benchmarks (run_id,input_name,input_png,input_sha256,reference_text,reference_sha256,reference_review_json,datalab_mode) VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)`, runID, inputName, png, sha256, reference, referenceSHA256, nullableJSON(referenceReviewJSON), mode)
	if err != nil {
		return 0, fmt.Errorf("save OCR input: %w", err)
	}
	for i, engine := range engines {
		_, err = tx.ExecContext(ctx, `INSERT INTO jobs (id,run_id,job_type,payload,current_state,failure_reason,retry_limit,attempt_count,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,'None',2,0,$6,$6)`, runID+int64(i)+1, runID, engine, inputName, job.Waiting, now)
		if err != nil {
			return 0, fmt.Errorf("create %s job: %w", engine, err)
		}
	}
	if strings.TrimSpace(reference) != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO jobs (id,run_id,job_type,payload,current_state,failure_reason,retry_limit,attempt_count,created_at,updated_at) VALUES ($1,$2,$3,$4,$5,'None',2,0,$6,$6)`, runID+int64(len(engines))+1, runID, "ocr/reference-ground-truth", reference, job.Waiting, now)
		if err != nil {
			return 0, fmt.Errorf("create OCR reference job: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit OCR benchmark: %w", err)
	}
	return runID, nil
}

func (r *Repository) FindOCRBenchmark(ctx context.Context, runID int64) (*OCRBenchmark, error) {
	var b OCRBenchmark
	const q = `SELECT run_id,input_name,input_png,input_sha256,reference_text,reference_sha256,reference_review_json,datalab_mode FROM ocr_benchmarks WHERE run_id=$1`
	if err := r.db.QueryRowContext(ctx, q, runID).Scan(&b.RunID, &b.InputName, &b.InputPNG, &b.InputSHA256, &b.Reference, &b.ReferenceSHA256, &b.ReferenceReviewJSON, &b.DatalabMode); err != nil {
		return nil, fmt.Errorf("find OCR benchmark %d: %w", runID, err)
	}
	return &b, nil
}

func nullableJSON(value []byte) any {
	if len(value) == 0 {
		return nil
	}
	return string(value)
}

// ReconcileOCRRunStatus derives the parent run state from its durable child jobs.
func (r *Repository) ReconcileOCRRunStatus(ctx context.Context, runID int64) error {
	const q = `
		UPDATE runs r
		SET status = CASE
			WHEN EXISTS (SELECT 1 FROM jobs j WHERE j.run_id=r.id AND j.current_state='RUNNING') THEN 'RUNNING'
			WHEN EXISTS (SELECT 1 FROM jobs j WHERE j.run_id=r.id AND j.current_state='WAITING') THEN 'WAITING'
			WHEN EXISTS (SELECT 1 FROM jobs j WHERE j.run_id=r.id AND j.current_state='STALLED') THEN 'STALLED'
			WHEN EXISTS (SELECT 1 FROM jobs j WHERE j.run_id=r.id AND j.current_state='FAILED') THEN 'FAILED'
			WHEN EXISTS (SELECT 1 FROM jobs j WHERE j.run_id=r.id) THEN 'COMPLETED'
			ELSE r.status END,
			updated_at = CURRENT_TIMESTAMP
		WHERE r.id=$1`
	result, err := r.db.ExecContext(ctx, q, runID)
	if err != nil {
		return fmt.Errorf("reconcile OCR run status: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return fmt.Errorf("OCR run %d not found", runID)
	}
	return nil
}

func (r *Repository) SaveOCRReport(ctx context.Context, runID int64, report []byte) error {
	res, err := r.db.ExecContext(ctx, `UPDATE ocr_benchmarks SET report_json=$2::jsonb WHERE run_id=$1`, runID, string(report))
	if err != nil {
		return fmt.Errorf("save OCR report: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("OCR benchmark %d not found", runID)
	}
	return nil
}

func (r *Repository) FindOCRReport(ctx context.Context, runID int64) ([]byte, error) {
	var report []byte
	err := r.db.QueryRowContext(ctx, `SELECT report_json FROM ocr_benchmarks WHERE run_id=$1`, runID).Scan(&report)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("OCR benchmark %d not found", runID)
	}
	if err != nil {
		return nil, fmt.Errorf("read OCR report: %w", err)
	}
	if len(report) == 0 {
		return nil, fmt.Errorf("OCR benchmark %d has no terminal report yet", runID)
	}
	return report, nil
}
