package ocr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"netforge/internal/job"
	"netforge/internal/storage/postgres"
	"netforge/internal/worker"
)

const (
	doclingJob   = "ocr/docling-rapidocr"
	datalabJob   = "ocr/datalab-convert"
	referenceJob = "ocr/reference-ground-truth"
)

type runStore struct {
	*postgres.Repository
	runID int64
}

func (s runStore) ClaimJobs(ctx context.Context, count int) ([]*job.Job, error) {
	return s.Repository.ClaimJobsForRun(ctx, count, s.runID)
}

func (s runStore) NextRetryAt(ctx context.Context) (*time.Time, error) {
	return s.Repository.NextRetryAtForRun(ctx, s.runID)
}

func (s runStore) RecoverExpiredAttempts(ctx context.Context) (int, error) {
	return s.Repository.RecoverExpiredAttemptsForRun(ctx, s.runID)
}

// Submit validates and durably accepts one image with two OCR jobs and a reference job.
func Submit(ctx context.Context, repo *postgres.Repository, folder, filename, referenceFile string) (int64, error) {
	path, err := ScanInputFolder(folder, filename)
	if err != nil {
		return 0, err
	}
	image, err := readValidatedPNG(path)
	if err != nil {
		return 0, fmt.Errorf("read accepted image: %w", err)
	}
	referenceHandle, err := os.Open(referenceFile)
	if err != nil {
		return 0, fmt.Errorf("read reference: %w", err)
	}
	defer referenceHandle.Close()
	reference, err := io.ReadAll(io.LimitReader(referenceHandle, 100001))
	if err != nil {
		return 0, fmt.Errorf("read reference: %w", err)
	}
	if len(reference) > 100000 {
		return 0, errors.New("reference exceeds 100 KB")
	}
	if visibleText(string(reference)) == "" {
		return 0, errors.New("reference has no visible text")
	}
	reviewJSON, _, err := readReferenceReview(referenceFile, reference)
	if err != nil {
		return 0, err
	}
	hash := sha256.Sum256(image)
	mode, err := DatalabMode()
	if err != nil {
		return 0, err
	}
	refHash := sha256.Sum256(reference)
	return repo.CreateOCRBenchmark(ctx, filename, image, hex.EncodeToString(hash[:]), string(reference), hex.EncodeToString(refHash[:]), reviewJSON, mode)
}

// SubmitBatchInput durably queues one mixed-format file. An empty reference is
// allowed: inference still runs, while Publish records that scoring was skipped.
func SubmitBatchInput(ctx context.Context, repo *postgres.Repository, path, referenceFile string) (int64, error) {
	return SubmitBatchInputWithRunID(ctx, repo, 0, path, referenceFile)
}

// SubmitBatchInputWithRunID uses a run ID already saved in a batch manifest.
func SubmitBatchInputWithRunID(ctx context.Context, repo *postgres.Repository, runID int64, path, referenceFile string) (int64, error) {
	data, err := ReadBatchInput(path)
	if err != nil {
		return 0, fmt.Errorf("read batch input: %w", err)
	}
	var reference string
	if referenceFile != "" {
		b, e := os.ReadFile(referenceFile)
		if e != nil {
			return 0, fmt.Errorf("read reference: %w", e)
		}
		if len(b) > 100000 {
			return 0, errors.New("reference exceeds 100 KB")
		}
		reference = string(b)
		if visibleText(reference) == "" {
			return 0, errors.New("reference has no visible text")
		}
	}
	reviewJSON, _, err := readReferenceReview(referenceFile, []byte(reference))
	if err != nil {
		return 0, err
	}
	hash := sha256.Sum256(data)
	mode, err := DatalabMode()
	if err != nil {
		return 0, err
	}
	refHash := sha256.Sum256([]byte(reference))
	if runID != 0 {
		return repo.CreateOCRBenchmarkWithID(ctx, runID, filepath.Base(path), data, hex.EncodeToString(hash[:]), reference, hex.EncodeToString(refHash[:]), reviewJSON, mode)
	}
	return repo.CreateOCRBenchmark(ctx, filepath.Base(path), data, hex.EncodeToString(hash[:]), reference, hex.EncodeToString(refHash[:]), reviewJSON, mode)
}

func DatalabMode() (string, error) {
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("DATALAB_MODE")))
	if mode == "" {
		mode = datalabMode
	}
	switch mode {
	case "lite", "fast", "balanced", "accurate":
		return mode, nil
	}
	return "", fmt.Errorf("unsupported DATALAB_MODE %q", mode)
}

// Execute resumes eligible jobs for one run. An already terminal run is safe to call again.
func Execute(ctx context.Context, repo *postgres.Repository, runID int64, outputFolder string, engines map[string]Engine) error {
	benchmark, err := repo.FindOCRBenchmark(ctx, runID)
	if err != nil {
		return err
	}
	jobs, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		return err
	}
	needsDocling, needsDatalab := false, false
	for _, current := range jobs {
		if current.CurrentState != job.Waiting && current.CurrentState != job.Stalled && current.CurrentState != job.Running {
			continue
		}
		needsDocling = needsDocling || current.Type == doclingJob
		needsDatalab = needsDatalab || current.Type == datalabJob
	}
	if needsDocling && engines[doclingJob] == nil {
		return errors.New("Docling is required because its job is unfinished")
	}
	if needsDatalab && engines[datalabJob] == nil {
		return errors.New("Datalab is required because its job is unfinished")
	}
	if client, ok := engines[datalabJob].(*Datalab); ok && needsDatalab {
		client.Mode = benchmark.DatalabMode
	}
	if err := repo.UpdateRunStatus(ctx, runID, job.Running); err != nil {
		return err
	}
	handler := func(ctx context.Context, current *job.Job) (*job.Output, error) {
		if current.Type == referenceJob {
			text := htmlToMarkdown(current.Payload)
			if visibleText(text) == "" {
				return nil, errors.New("reference job has no visible expected text")
			}
			return &job.Output{Format: "markdown", Raw: []byte(current.Payload), Text: text}, nil
		}
		engine := engines[current.Type]
		if engine == nil {
			return nil, fmt.Errorf("unknown OCR job type %q", current.Type)
		}
		inputDir, err := os.MkdirTemp("", "netforge-ocr-input-*")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(inputDir)
		inputPath := filepath.Join(inputDir, filepath.Base(benchmark.InputName))
		if err := os.WriteFile(inputPath, benchmark.InputPNG, 0600); err != nil {
			return nil, err
		}
		result, err := engine.Extract(ctx, inputPath)
		if err != nil {
			var netErr net.Error
			if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &netErr) || IsTemporary(err) {
				return nil, errors.Join(job.ErrNetworkTimeout, err)
			}
			return nil, err
		}
		if result.Format == "" || len(result.Raw) == 0 || result.Text == "" {
			return nil, errors.New("OCR engine returned an incomplete result")
		}
		return &job.Output{Format: result.Format, Raw: result.Raw, Text: result.Text}, nil
	}
	poolErr := worker.PoolWithResult(ctx, 2, handler, runStore{repo, runID}, 5*time.Minute)
	// Terminal outputs remain publishable even if another job or the pool failed.
	publishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	reconcileErr := repo.ReconcileOCRRunStatus(publishCtx, runID)
	publishErr := Publish(publishCtx, repo, benchmark, outputFolder)
	return errors.Join(poolErr, reconcileErr, publishErr)
}

func DefaultEngines() map[string]Engine {
	return map[string]Engine{
		doclingJob: NewDocling(os.Getenv("DOCLING_BINARY")),
		datalabJob: NewDatalabFromEnv(),
	}
}

type EngineReport struct {
	JobID           int64           `json:"job_id"`
	Engine          string          `json:"engine"`
	State           string          `json:"state"`
	PageCount       int             `json:"page_count,omitempty"`
	Attempts        int64           `json:"attempts"`
	QueuedAt        time.Time       `json:"queued_at,omitempty"`
	AttemptHistory  []AttemptReport `json:"attempt_history,omitempty"`
	LatencyMS       int64           `json:"last_attempt_latency_ms"`
	CER             *float64        `json:"cer,omitempty"`
	WER             *float64        `json:"wer,omitempty"`
	OutputSHA256    string          `json:"output_sha256,omitempty"`
	RawFormat       string          `json:"raw_format,omitempty"`
	TextFormat      string          `json:"text_format,omitempty"`
	Text            string          `json:"text,omitempty"`
	FailureReason   string          `json:"failure_reason,omitempty"`
	EvaluationError string          `json:"evaluation_error,omitempty"`
}

type AttemptReport struct {
	Number          int64      `json:"number"`
	WorkerID        string     `json:"worker_id,omitempty"`
	Outcome         string     `json:"outcome"`
	QueuedAt        time.Time  `json:"queued_at"`
	StartedAt       time.Time  `json:"started_at"`
	QueueWaitMS     int64      `json:"queue_wait_ms"`
	LastHeartbeatAt time.Time  `json:"last_heartbeat_at"`
	LeaseExpiresAt  time.Time  `json:"lease_expires_at"`
	EndedAt         *time.Time `json:"ended_at,omitempty"`
	RecoveredAt     *time.Time `json:"recovered_at,omitempty"`
	DurationMS      *int64     `json:"duration_ms,omitempty"`
	ErrorCategory   string     `json:"error_category,omitempty"`
	FailureReason   string     `json:"failure_reason,omitempty"`
}

type Report struct {
	RunID                  int64           `json:"run_id"`
	InputName              string          `json:"input_name"`
	InputSHA256            string          `json:"input_sha256"`
	DatalabMode            string          `json:"datalab_mode"`
	ReferenceSHA256        string          `json:"reference_sha256"`
	ReferenceReviewStatus  string          `json:"reference_review_status"`
	ReferenceReviewedBy    string          `json:"reference_reviewed_by,omitempty"`
	ReferenceReviewedAt    time.Time       `json:"reference_reviewed_at,omitempty"`
	ReferenceSourcePages   int             `json:"reference_source_pages,omitempty"`
	ReferencePagesReviewed int             `json:"reference_pages_reviewed,omitempty"`
	ReferenceJobID         int64           `json:"reference_job_id,omitempty"`
	ReferenceQueuedAt      time.Time       `json:"reference_queued_at,omitempty"`
	ReferenceHistory       []AttemptReport `json:"reference_attempt_history,omitempty"`
	ReferenceState         string          `json:"reference_job_state,omitempty"`
	ReferenceAttempts      int64           `json:"reference_job_attempts,omitempty"`
	ReferenceLatencyMS     int64           `json:"reference_job_latency_ms,omitempty"`
	ReferenceFailure       string          `json:"reference_job_failure,omitempty"`
	ReferenceText          string          `json:"reference_text,omitempty"`
	Normalization          string          `json:"normalization"`
	Note                   string          `json:"note"`
	SkippedEngines         []string        `json:"skipped_engines,omitempty"`
	Engines                []EngineReport  `json:"engines"`
}

func loadAttemptHistory(ctx context.Context, repo *postgres.Repository, current *job.Job) ([]AttemptReport, error) {
	attempts, err := repo.FindAttemptsByJobID(ctx, current.ID)
	if err != nil {
		return nil, err
	}
	queuedAt := current.CreatedAt
	reports := make([]AttemptReport, 0, len(attempts))
	for _, attempt := range attempts {
		wait := attempt.StartedAt.Sub(queuedAt)
		if wait < 0 {
			wait = 0
		}
		report := AttemptReport{
			Number: attempt.AttemptNumber, WorkerID: attempt.WorkerID, Outcome: string(attempt.Outcome),
			QueuedAt: queuedAt, StartedAt: attempt.StartedAt, QueueWaitMS: wait.Milliseconds(),
			LastHeartbeatAt: attempt.LastHeartbeatAt, LeaseExpiresAt: attempt.LeaseExpiresAt,
			EndedAt: attempt.EndedAt, RecoveredAt: attempt.RecoveredAt,
			ErrorCategory: string(attempt.ErrorCategory), FailureReason: attempt.FailureReason,
		}
		if attempt.DurationKnown {
			durationMS := attempt.Duration.Milliseconds()
			report.DurationMS = &durationMS
		}
		reports = append(reports, report)
		if attempt.EndedAt != nil {
			queuedAt = *attempt.EndedAt
		} else if attempt.RecoveredAt != nil {
			queuedAt = *attempt.RecoveredAt
		} else {
			queuedAt = attempt.StartedAt
		}
	}
	return reports, nil
}

// Publish reads terminal states from PostgreSQL, then atomically exports files.
// Repeating it after an export failure is safe.
func Publish(ctx context.Context, repo *postgres.Repository, benchmark *postgres.OCRBenchmark, outputFolder string) error {
	if strings.TrimSpace(outputFolder) == "" {
		return errors.New("output folder is required")
	}
	jobs, err := repo.FindByRunID(ctx, benchmark.RunID)
	if err != nil {
		return err
	}
	if len(jobs) < 1 {
		return fmt.Errorf("OCR run %d has no jobs", benchmark.RunID)
	}
	engineCount := 0
	hasDatalab := false
	for _, current := range jobs {
		if current.Type == referenceJob {
			continue
		}
		engineCount++
		if current.Type == datalabJob {
			hasDatalab = true
		}
	}
	if engineCount == 0 {
		return fmt.Errorf("OCR run %d has no inference jobs", benchmark.RunID)
	}
	referenceText := benchmark.Reference
	var referenceJobState string
	var referenceJobID int64
	var referenceAttempts int64
	var referenceLatencyMS int64
	var referenceJobError string
	var referenceQueuedAt time.Time
	var referenceHistory []AttemptReport
	allTerminal := true
	for _, current := range jobs {
		if current.Type != referenceJob {
			continue
		}
		referenceJobState = string(current.CurrentState)
		referenceJobID = current.ID
		referenceQueuedAt = current.CreatedAt
		referenceAttempts = current.AttemptCount
		referenceLatencyMS = current.LatestAttemptDuration.Milliseconds()
		referenceHistory, err = loadAttemptHistory(ctx, repo, current)
		if err != nil {
			return fmt.Errorf("load reference job %d attempt history: %w", current.ID, err)
		}
		switch current.CurrentState {
		case job.Completed:
			output, findErr := repo.FindOutput(ctx, current.ID)
			if findErr != nil {
				return findErr
			}
			referenceText = output.Text
		case job.Failed:
			referenceJobError = current.FailureReason
			referenceText = ""
		default:
			allTerminal = false
		}
	}
	refHash := benchmark.ReferenceSHA256
	if refHash == "" && benchmark.Reference != "" {
		legacyHash := sha256.Sum256([]byte(benchmark.Reference))
		refHash = hex.EncodeToString(legacyHash[:])
	}
	referenceReviewed := strings.TrimSpace(benchmark.Reference) == ""
	reviewStatus := "NOT_REQUIRED"
	var review ReferenceReview
	if strings.TrimSpace(benchmark.Reference) != "" {
		reviewStatus = "PENDING_SECOND_REVIEW"
		if len(benchmark.ReferenceReviewJSON) > 0 && json.Unmarshal(benchmark.ReferenceReviewJSON, &review) == nil {
			refBytesHash := sha256.Sum256([]byte(benchmark.Reference))
			referenceReviewed = review.ReferenceSHA256 == hex.EncodeToString(refBytesHash[:]) && review.ReferenceSHA256 == refHash &&
				strings.TrimSpace(review.ReviewedBy) != "" && !review.ReviewedAt.IsZero() && review.SourcePages > 0 &&
				review.PagesReviewed == review.SourcePages && review.TranscriptionConfirmed && review.PageCoverageConfirmed
		}
		if referenceReviewed {
			reviewStatus = "SECOND_REVIEW_COMPLETE"
		}
	}
	report := Report{RunID: benchmark.RunID, InputName: benchmark.InputName, InputSHA256: benchmark.InputSHA256,
		ReferenceSHA256: refHash, ReferenceReviewStatus: reviewStatus, ReferenceReviewedBy: review.ReviewedBy, ReferenceReviewedAt: review.ReviewedAt,
		ReferenceSourcePages: review.SourcePages, ReferencePagesReviewed: review.PagesReviewed,
		ReferenceJobID: referenceJobID, ReferenceState: referenceJobState,
		ReferenceAttempts: referenceAttempts, ReferenceLatencyMS: referenceLatencyMS, ReferenceFailure: referenceJobError,
		ReferenceQueuedAt: referenceQueuedAt, ReferenceHistory: referenceHistory,
		ReferenceText: referenceText, DatalabMode: benchmark.DatalabMode, Normalization: "markdown-visible-v1",
		Note: "Per-file results depend on the supplied reference and input format; do not treat one corpus run as a general model ranking.", Engines: make([]EngineReport, 0, 2)}
	if strings.EqualFold(filepath.Ext(benchmark.InputName), ".txt") && !hasDatalab {
		report.SkippedEngines = []string{"ocr/datalab-convert skipped: the Convert API rejected plain-text input; Docling and the reference worker processed this file."}
	}
	type artifact struct {
		name string
		data []byte
	}
	var artifacts []artifact
	runDir := filepath.Join(outputFolder, fmt.Sprint(benchmark.RunID))
	for _, current := range jobs {
		if current.Type == referenceJob {
			if current.CurrentState == job.Completed {
				output, findErr := repo.FindOutput(ctx, current.ID)
				if findErr != nil {
					return findErr
				}
				artifacts = append(artifacts, artifact{"reference-ground-truth.md", []byte(output.Text)})
			}
			continue
		}
		attemptHistory, historyErr := loadAttemptHistory(ctx, repo, current)
		if historyErr != nil {
			return fmt.Errorf("load %s job %d attempt history: %w", current.Type, current.ID, historyErr)
		}
		item := EngineReport{JobID: current.ID, Engine: current.Type, State: string(current.CurrentState), Attempts: current.AttemptCount, QueuedAt: current.CreatedAt, AttemptHistory: attemptHistory, LatencyMS: current.LatestAttemptDuration.Milliseconds()}
		name := "docling-rapidocr"
		if current.Type == datalabJob {
			name = "datalab-convert"
		}
		switch current.CurrentState {
		case job.Completed:
			output, err := repo.FindOutput(ctx, current.ID)
			if err != nil {
				return err
			}
			artifacts = append(artifacts, artifact{name + ".raw", output.Raw})
			textExt := ".txt"
			if current.Type == datalabJob {
				textExt = ".md"
			}
			artifacts = append(artifacts, artifact{name + textExt, []byte(output.Text)})
			hash := sha256.Sum256(output.Raw)
			item.OutputSHA256 = hex.EncodeToString(hash[:])
			item.RawFormat = output.Format
			item.TextFormat = "markdown"
			item.Text = output.Text
			if current.Type == datalabJob {
				var providerMetadata datalabResponse
				if json.Unmarshal(output.Raw, &providerMetadata) == nil {
					item.PageCount = providerMetadata.PageCount
				}
			}
			if referenceJobError != "" {
				item.EvaluationError = "reference job failed: " + referenceJobError
			} else if referenceJobID != 0 && referenceJobState != string(job.Completed) {
				item.EvaluationError = "reference job did not complete; scoring withheld"
			} else if !referenceReviewed {
				item.EvaluationError = "second review required: add a matching review sidecar confirming transcription and full page coverage"
			} else if item.PageCount > 0 && review.SourcePages != item.PageCount {
				item.EvaluationError = fmt.Sprintf("page-count mismatch: reference review covers %d source page(s), Datalab reports %d", review.SourcePages, item.PageCount)
			} else {
				cer, wer, scoreErr := Score(referenceText, output.Text)
				if scoreErr != nil {
					item.EvaluationError = scoreErr.Error()
				} else {
					item.CER = &cer
					item.WER = &wer
				}
			}
		case job.Failed:
			item.FailureReason = current.FailureReason
			failure, _ := json.MarshalIndent(item, "", "  ")
			artifacts = append(artifacts, artifact{name + ".failure.json", failure})
		default:
			allTerminal = false
		}
		report.Engines = append(report.Engines, item)
	}
	if !allTerminal {
		return nil
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := repo.SaveOCRReport(ctx, benchmark.RunID, data); err != nil {
		return err
	}
	// PostgreSQL is the durable source of truth. Only after the terminal report
	// commits do we create the export directory and write reproducible artifacts.
	if err := os.MkdirAll(runDir, 0750); err != nil {
		return fmt.Errorf("create output folder after report persistence: %w", err)
	}
	for _, file := range artifacts {
		if err := writeAtomic(filepath.Join(runDir, file.name), file.data); err != nil {
			return err
		}
	}
	return writeAtomic(filepath.Join(runDir, "report.json"), append(data, '\n'))
}

func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".netforge-*")
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return fmt.Errorf("write output: %w", err)
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return fmt.Errorf("publish output: %w", err)
	}
	return nil
}
