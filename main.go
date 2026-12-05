package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"netforge/internal/job"
	"netforge/internal/ocr"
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
	if len(os.Args) > 1 && os.Args[1] == "ocr-intake" {
		if err := runOCRIntake(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if len(os.Args) > 1 {
		var err error
		switch os.Args[1] {
		case "ocr-benchmark":
			err = runOCRBenchmark(ctx, os.Args[2:])
		case "ocr-batch":
			err = runOCRBatch(ctx, os.Args[2:])
		case "ocr-batch-resume":
			err = resumeOCRBatch(ctx, os.Args[2:])
		case "ocr-batch-report":
			err = renderSavedOCRBatchReport(os.Args[2:])
		case "ocr-resume":
			err = resumeOCRBenchmark(ctx, os.Args[2:])
		case "ocr-report":
			err = showOCRReport(ctx, os.Args[2:])
		default:
			err = fmt.Errorf("unknown command %q", os.Args[1])
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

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

type batchItemReport struct {
	Input     string          `json:"input"`
	Reference string          `json:"reference,omitempty"`
	RunID     int64           `json:"run_id,omitempty"`
	Report    json.RawMessage `json:"report,omitempty"`
	Error     string          `json:"error,omitempty"`
}
type batchReport struct {
	CreatedAt   time.Time         `json:"created_at"`
	InputFolder string            `json:"input_folder"`
	Policy      string            `json:"format_policy"`
	Items       []batchItemReport `json:"items"`
	Skipped     []string          `json:"skipped"`
	CrashEvents []crashEvent      `json:"crash_events,omitempty"`
}

type crashEvent struct {
	Scenario   string    `json:"scenario"`
	Event      string    `json:"event"`
	OccurredAt time.Time `json:"occurred_at"`
	RunID      int64     `json:"run_id,omitempty"`
	JobID      int64     `json:"job_id,omitempty"`
	Attempt    int64     `json:"attempt,omitempty"`
	WorkerID   string    `json:"worker_id,omitempty"`
	ProcessID  int       `json:"process_id,omitempty"`
	Signal     string    `json:"signal,omitempty"`
	Detail     string    `json:"detail,omitempty"`
}

type pendingBatchInput struct {
	Path      string `json:"path"`
	Reference string `json:"reference,omitempty"`
	RunID     int64  `json:"run_id,omitempty"`
}

type batchManifest struct {
	OutputBase string              `json:"output_base"`
	Report     batchReport         `json:"report"`
	Pending    []pendingBatchInput `json:"pending_inputs,omitempty"`
}

// ocr-batch processes each supported top-level file through both real engines.
func runOCRBatch(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: netforge ocr-batch <input-folder> <combined-report-name.json|md>")
	}
	inputs, skipped, err := ocr.ScanBatchFolder(args[0])
	if err != nil {
		return err
	}
	repo, db, err := NewPostgresRepo()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := checkOCRBatchPrerequisites(inputs); err != nil {
		return err
	}
	basePath := strings.TrimSuffix(args[1], filepath.Ext(args[1]))
	manifestPath := batchManifestPath(basePath)
	if _, err := os.Stat(manifestPath); err == nil {
		return fmt.Errorf("unfinished batch manifest exists; resume it with: netforge ocr-batch-resume %s", manifestPath)
	}
	report := batchReport{CreatedAt: time.Now().UTC(), InputFolder: args[0], Policy: "Top-level PNG/JPEG, PDF, DOC/DOCX, PPT/PPTX and TXT files up to 10 MiB are processed. Datalab and Docling run for document/image formats; TXT runs through Docling because the Convert API rejects plain-text uploads. Raster headers and dimensions are validated. *-reference.txt, *-reference.md and *.reference.txt sidecars are excluded. Matching sidecars or bundled references are processed by an OCR reference worker job before scoring. Unsupported extensions and non-regular entries are listed in skipped.", Items: make([]batchItemReport, 0, len(inputs)), Skipped: skipped}
	manifest := batchManifest{OutputBase: basePath, Report: report}
	for _, path := range inputs {
		manifest.Pending = append(manifest.Pending, pendingBatchInput{Path: path, Reference: findBatchReference(filepath.Dir(path), filepath.Base(path))})
	}
	if err := writeBatchManifest(manifestPath, manifest); err != nil {
		return err
	}
	if err := continueOCRBatch(ctx, repo, &manifest, manifestPath); err != nil {
		return err
	}
	fmt.Printf("OCR batch reports are complete. Resume manifest removed: %s\n", manifestPath)
	return nil
}

func batchManifestPath(outputBase string) string { return outputBase + ".resume.json" }

func writeBatchManifest(path string, manifest batchManifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return writeBatchReport(path, append(data, '\n'))
}

func resumeOCRBatch(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: netforge ocr-batch-resume <batch.resume.json>")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return fmt.Errorf("read batch manifest: %w", err)
	}
	var manifest batchManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fmt.Errorf("decode batch manifest: %w", err)
	}
	if manifest.OutputBase == "" {
		return errors.New("batch manifest has no output base path")
	}
	repo, db, err := NewPostgresRepo()
	if err != nil {
		return err
	}
	defer db.Close()
	if err := continueOCRBatch(ctx, repo, &manifest, args[0]); err != nil {
		return err
	}
	fmt.Printf("Resumed batch reports are complete. Resume manifest removed: %s\n", args[0])
	return nil
}

func continueOCRBatch(ctx context.Context, repo *postgres.Repository, manifest *batchManifest, manifestPath string) error {
	if err := submitPendingBatchInputs(ctx, repo, manifest, manifestPath); err != nil {
		return err
	}
	tempOutput, err := os.MkdirTemp("", "netforge-ocr-batch-resume-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tempOutput)
	for i := range manifest.Report.Items {
		item := &manifest.Report.Items[i]
		if item.RunID == 0 {
			continue
		}
		// A prior resume may have recorded a transient execution error. Clear it
		// before retrying so a successful recovery does not retain stale failure text.
		item.Error = ""
		fmt.Printf("Executing OCR run %d for %s\n", item.RunID, item.Input)
		jobs, jobErr := repo.FindByRunID(ctx, item.RunID)
		if jobErr != nil {
			item.Error = jobErr.Error()
		} else if prereqErr := checkOCRJobPrerequisites(jobs); prereqErr != nil {
			item.Error = prereqErr.Error()
		} else if err := ocr.Execute(ctx, repo, item.RunID, tempOutput, ocr.DefaultEngines()); err != nil {
			item.Error = err.Error()
		}
		if saved, err := repo.FindOCRReport(ctx, item.RunID); err == nil {
			item.Report = json.RawMessage(saved)
		} else if item.Error == "" {
			item.Error = err.Error()
		}
		if err := writeBatchManifest(manifestPath, *manifest); err != nil {
			return err
		}
	}
	if err := writeBatchArtifacts(manifest.Report, manifest.OutputBase); err != nil {
		return err
	}
	for _, item := range manifest.Report.Items {
		if item.RunID != 0 && len(item.Report) == 0 {
			return fmt.Errorf("run %d has no terminal report; keeping resume manifest at %s", item.RunID, manifestPath)
		}
		if item.RunID != 0 {
			terminal, err := isBatchReportTerminal(item.Report)
			if err != nil {
				return fmt.Errorf("inspect run %d terminal report: %w", item.RunID, err)
			}
			if !terminal {
				return fmt.Errorf("run %d still has nonterminal jobs; keeping resume manifest at %s", item.RunID, manifestPath)
			}
		}
	}
	if err := os.Remove(manifestPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove completed batch manifest: %w", err)
	}
	return nil
}

// Persist a run ID before acceptance so a killed process can find the same run.
func submitPendingBatchInputs(ctx context.Context, repo *postgres.Repository, manifest *batchManifest, manifestPath string) error {
	for len(manifest.Pending) > 0 {
		pending := &manifest.Pending[0]
		if pending.RunID == 0 {
			pending.RunID = time.Now().UTC().UnixNano()
			if err := writeBatchManifest(manifestPath, *manifest); err != nil {
				return err
			}
		}
		item := batchItemReport{Input: filepath.Base(pending.Path)}
		if pending.Reference != "" {
			item.Reference = filepath.Base(pending.Reference)
		}
		accepted, err := repo.FindOCRBenchmark(ctx, pending.RunID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err == nil && accepted.InputName != item.Input {
			return fmt.Errorf("reserved OCR run %d belongs to %q, not %q", pending.RunID, accepted.InputName, item.Input)
		}
		if err == nil {
			item.RunID = pending.RunID
			fmt.Printf("Recovered accepted OCR batch input %s (run %d)\n", item.Input, item.RunID)
		} else if runID, submitErr := ocr.SubmitBatchInputWithRunID(ctx, repo, pending.RunID, pending.Path, pending.Reference); submitErr != nil {
			item.Error = submitErr.Error()
		} else {
			item.RunID = runID
			fmt.Printf("Accepted OCR batch input %s (run %d)\n", item.Input, runID)
		}
		manifest.Report.Items = append(manifest.Report.Items, item)
		manifest.Pending = manifest.Pending[1:]
		if err := writeBatchManifest(manifestPath, *manifest); err != nil {
			return err
		}
	}
	return nil
}

func isBatchReportTerminal(data json.RawMessage) (bool, error) {
	var result ocr.Report
	if err := json.Unmarshal(data, &result); err != nil {
		return false, err
	}
	if result.ReferenceJobID != 0 && result.ReferenceState != "COMPLETED" && result.ReferenceState != "FAILED" {
		return false, nil
	}
	seenDocling, seenDatalab := false, false
	for _, engine := range result.Engines {
		switch engine.Engine {
		case "ocr/docling-rapidocr":
			seenDocling = true
		case "ocr/datalab-convert":
			seenDatalab = true
		}
		if engine.State != "COMPLETED" && engine.State != "FAILED" {
			return false, nil
		}
	}
	if !seenDatalab && len(result.SkippedEngines) == 0 {
		return false, nil
	}
	return seenDocling, nil
}

func writeBatchArtifacts(report batchReport, basePath string) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := writeBatchReport(basePath+".json", append(data, '\n')); err != nil {
		return err
	}
	markdown, err := renderBatchMarkdown(report)
	if err != nil {
		return err
	}
	if err := writeBatchReport(basePath+".md", markdown); err != nil {
		return err
	}
	fmt.Printf("Combined OCR reports:\n  JSON: %s.json\n  Markdown: %s.md\n", basePath, basePath)
	return nil
}

// renderSavedOCRBatchReport rebuilds the readable report without submitting
// work or calling OCR providers; it uses the saved JSON evidence as-is.
func renderSavedOCRBatchReport(args []string) error {
	if len(args) != 1 {
		return errors.New("usage: netforge ocr-batch-report <combined-report.json>")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return fmt.Errorf("read saved batch report: %w", err)
	}
	var report batchReport
	if err := json.Unmarshal(data, &report); err != nil {
		return fmt.Errorf("decode saved batch report: %w", err)
	}
	markdown, err := renderBatchMarkdown(report)
	if err != nil {
		return err
	}
	markdownPath := strings.TrimSuffix(args[0], filepath.Ext(args[0])) + ".md"
	if err := writeBatchReport(markdownPath, markdown); err != nil {
		return err
	}
	fmt.Printf("Rebuilt Markdown report from saved JSON (no OCR jobs run): %s\n", markdownPath)
	return nil
}

func renderBatchMarkdown(report batchReport) ([]byte, error) {
	var b strings.Builder
	stats, err := summarizeBatchScores(report)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, "# OCR Batch Report\n\n- **Created:** %s\n- **Input folder:** `%s`\n- **Inputs processed:** %d\n- **Reference jobs completed:** %d\n- **Inputs with at least one aggregate-eligible score:** %d\n- **Individual outputs included in aggregates:** %d\n- **Outputs held out by review/quality gate:** %d\n\n", report.CreatedAt.Format(time.RFC3339), report.InputFolder, len(report.Items), stats.referenceJobs, stats.scoredItems, stats.scoredOutputs, stats.excludedScores)
	b.WriteString("## Executive summary\n\n")
	b.WriteString("CER (character error rate) and WER (word error rate) are edit errors divided by reference characters/words. Lower is better; `0%` is an exact match. Values can exceed `100%` when extra or incorrect output is longer than the reference. The averages below are macro averages: each scored input counts once, regardless of document length. They are descriptive for this corpus, whose files include related format/page variants.\n\n")
	ledger, outcomes, err := buildBatchRunLedger(report)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(&b, "## Run ledger — every input\n\n**Pass:** %d · **Review:** %d · **Fail:** %d · **Incomplete:** %d. `PASS` means required jobs and scoring completed; `REVIEW` means execution completed but an OCR/reference quality warning needs inspection. Each row is one durable NetForge run; the detailed sections below include job IDs, failure reasons, hashes, references, and extracted text.\n\n| Input | Run ID | Reference job | Docling job | Datalab job | Run outcome |\n|---|---:|---|---|---|---|\n", outcomes.pass, outcomes.review, outcomes.fail, outcomes.incomplete)
	for _, row := range ledger {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | **%s** |\n", markdownTableCell(row.input), row.runID, markdownTableCell(row.reference), markdownTableCell(row.docling), markdownTableCell(row.datalab), row.outcome)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "Persisted lease-abandoned attempts (recovery events): **%d**. These mean the lease expired without a saved outcome; the attempt history shows worker identity and timing. Expiry alone cannot distinguish a process crash from a long pause or database/network interruption.\n\n", stats.abandonedAttempts)
	if outcomes.fail > 0 || outcomes.incomplete > 0 {
		b.WriteString("### Failed or incomplete run details\n\n")
		for _, row := range ledger {
			if row.outcome == "PASS" {
				continue
			}
			fmt.Fprintf(&b, "- **%s — %s:** %s\n", row.outcome, row.input, markdownTableCell(strings.Join(row.problems, "; ")))
		}
		b.WriteString("\n")
	}
	b.WriteString("### Overall metric comparison\n\n")
	b.WriteString("| Engine | Scored files | Mean CER | Mean WER |\n|---|---:|---:|---:|\n")
	for _, engineName := range []string{"ocr/docling-rapidocr", "ocr/datalab-convert"} {
		if agg, ok := stats.byEngine[engineName]; ok {
			fmt.Fprintf(&b, "| %s | %d | %.2f%% | %.2f%% |\n", engineName, agg.count, 100*agg.cerSum/float64(agg.count), 100*agg.werSum/float64(agg.count))
		} else {
			fmt.Fprintf(&b, "| %s | 0 | n/a | n/a |\n", engineName)
		}
	}
	b.WriteString("\n")
	if len(stats.referenceFlags) > 0 {
		b.WriteString("### Reference/scope checks to review\n\n")
		for _, flag := range stats.referenceFlags {
			fmt.Fprintf(&b, "- %s\n", flag)
		}
		b.WriteString("These flags identify unusually large output/reference length differences or error rates over 100%. Flagged outputs are omitted from macro averages and paired wins until page coverage and reference transcription are reviewed. The reference worker does not perform this review.\n\n")
	}
	if stats.paired > 0 {
		fmt.Fprintf(&b, "On the %d inputs with both engines scored, lower CER: Docling %d, Datalab %d, tie %d; lower WER: Docling %d, Datalab %d, tie %d. These counts compare only the paired inputs and do not establish a general model ranking.\n\n", stats.paired, stats.cerWins[0], stats.cerWins[1], stats.cerWins[2], stats.werWins[0], stats.werWins[1], stats.werWins[2])
	}
	if stats.regradedInputs > 0 {
		fmt.Fprintf(&b, "## Offline re-score against current references\n\nSaved OCR text was re-scored against %d current reference file(s) whose text changed or whose second-review record was added after the original run. No OCR provider or database worker ran for this calculation. Original run-time job and scoring evidence remains unchanged; these offline values are a separate comparison.\n\n| Engine | Re-scored outputs | Mean CER | Mean WER |\n|---|---:|---:|---:|\n", stats.regradedInputs)
		for _, engineName := range []string{"ocr/docling-rapidocr", "ocr/datalab-convert"} {
			if agg, ok := stats.offlineByEngine[engineName]; ok {
				fmt.Fprintf(&b, "| %s | %d | %.2f%% | %.2f%% |\n", engineName, agg.count, 100*agg.cerSum/float64(agg.count), 100*agg.werSum/float64(agg.count))
			}
		}
		inputs := make([]string, 0, len(stats.offlineByItem))
		for input := range stats.offlineByItem {
			inputs = append(inputs, input)
		}
		sort.Strings(inputs)
		for _, input := range inputs {
			byEngine := stats.offlineByItem[input]
			fmt.Fprintf(&b, "\n- **Updated reference for `%s`:** `%s`\n", input, stats.regradedReferences[input])
			for _, engineName := range []string{"ocr/docling-rapidocr", "ocr/datalab-convert"} {
				if score, ok := byEngine[engineName]; ok {
					fmt.Fprintf(&b, "  - %s: CER %.2f%%, WER %.2f%%\n", engineName, 100*score.cer, 100*score.wer)
				}
			}
		}
		b.WriteString("\n")
	}
	if len(report.CrashEvents) > 0 {
		b.WriteString("## Crash and interruption events\n\nThe following events were captured by the crash-lab driver while it performed real process signals or PostgreSQL outages. Attempt history below shows the corresponding durable job/worker outcomes.\n\n| Scenario | Event | Time (UTC) | Run/job/attempt | Worker | Process/signal | Detail |\n|---|---|---|---|---|---|---|\n")
		for _, event := range report.CrashEvents {
			fmt.Fprintf(&b, "| %s | **%s** | %s | run %d / job %d / attempt %d | `%s` | PID %d / %s | %s |\n", markdownTableCell(event.Scenario), markdownTableCell(event.Event), event.OccurredAt.UTC().Format(time.RFC3339Nano), event.RunID, event.JobID, event.Attempt, markdownTableCell(event.WorkerID), event.ProcessID, markdownTableCell(event.Signal), markdownTableCell(event.Detail))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "## Processing policy\n\n%s\n\n## Per-input results\n", report.Policy)
	for _, item := range report.Items {
		fmt.Fprintf(&b, "\n---\n\n## %s\n\n", item.Input)
		if item.Reference != "" {
			fmt.Fprintf(&b, "- **Reference:** `%s`\n", item.Reference)
		} else {
			b.WriteString("- **Reference:** none; OCR ran without CER/WER scoring\n")
		}
		if item.RunID != 0 {
			fmt.Fprintf(&b, "- **NetForge run:** `%d`\n", item.RunID)
		}
		if item.Error != "" {
			fmt.Fprintf(&b, "- **Batch error:** %s\n", item.Error)
		}
		if len(item.Report) == 0 {
			if item.Error == "" {
				b.WriteString("\nNo terminal report was saved for this input.\n")
			}
			continue
		}
		var result ocr.Report
		if err := json.Unmarshal(item.Report, &result); err != nil {
			return nil, fmt.Errorf("render report for %s: %w", item.Input, err)
		}
		fmt.Fprintf(&b, "\n**Input SHA-256:** `%s`  \n**Reference SHA-256:** `%s`  \n**Datalab mode:** `%s`  \n**Normalization:** `%s`  \n\n> %s\n", result.InputSHA256, result.ReferenceSHA256, result.DatalabMode, result.Normalization, result.Note)
		if result.ReferenceJobID != 0 {
			fmt.Fprintf(&b, "\n### Reference check\n\n- **Reference file:** `%s`\n- **Frozen source SHA-256:** `%s`\n- **Second review:** %s\n- **Worker job:** `%d` (%s, %d attempt(s))\n- **Normalized reference length:** %d characters / %d words\n", item.Reference, result.ReferenceSHA256, result.ReferenceReviewStatus, result.ReferenceJobID, result.ReferenceState, result.ReferenceAttempts, len([]rune(ocr.NormalizeVisibleText(result.ReferenceText))), len(strings.Fields(ocr.NormalizeVisibleText(result.ReferenceText))))
			if result.ReferenceReviewStatus == "SECOND_REVIEW_COMPLETE" {
				fmt.Fprintf(&b, "- **Reviewed by:** %s at %s; page coverage %d/%d pages confirmed\n", markdownTableCell(result.ReferenceReviewedBy), result.ReferenceReviewedAt.Format(time.RFC3339), result.ReferencePagesReviewed, result.ReferenceSourcePages)
			} else if result.ReferenceReviewStatus == "PENDING_SECOND_REVIEW" {
				b.WriteString("- **Scoring gate:** CER/WER are withheld until a hash-matched review sidecar confirms transcription and full page coverage.\n")
			}
			if result.ReferenceFailure != "" {
				fmt.Fprintf(&b, "- **Failure:** %s\n", result.ReferenceFailure)
			}
			writeAttemptHistory(&b, result.ReferenceQueuedAt, result.ReferenceHistory)
			fmt.Fprintf(&b, "\nThe reference worker confirms that this text was loaded and persisted. It does not independently certify that the reference matches the input; inspect the prepared text below for scope and transcription errors.\n")
			if result.ReferenceText != "" {
				fmt.Fprintf(&b, "\n#### Prepared reference text\n\n%s\n", fencedText(result.ReferenceText))
			}
		}
		if byEngine := stats.offlineByItem[item.Input]; len(byEngine) > 0 {
			fmt.Fprintf(&b, "\n### Offline re-score using review-approved reference `%s`\n\nThese scores use stored provider text and the current reference file `%s`. They are recalculated comparisons only; the original reference-job and attempt evidence above is unchanged.\n\n| Engine | CER | WER |\n|---|---:|---:|\n", item.Reference, stats.regradedReferences[item.Input])
			for _, engineName := range []string{"ocr/docling-rapidocr", "ocr/datalab-convert"} {
				if score, ok := byEngine[engineName]; ok {
					fmt.Fprintf(&b, "| %s | %.2f%% | %.2f%% |\n", engineName, 100*score.cer, 100*score.wer)
				}
			}
		}
		if result.ReferenceText != "" && result.ReferenceReviewStatus == "SECOND_REVIEW_COMPLETE" {
			fmt.Fprintf(&b, "\n### Engine comparison\n\n| Engine | State | CER (lower is better) | WER (lower is better) | Last attempt |\n|---|---|---:|---:|---:|\n")
			for _, engine := range result.Engines {
				cer, wer := "n/a", "n/a"
				if engine.CER != nil {
					cer = fmt.Sprintf("%.2f%%", 100*(*engine.CER))
				}
				if engine.WER != nil {
					wer = fmt.Sprintf("%.2f%%", 100*(*engine.WER))
				}
				fmt.Fprintf(&b, "| %s | %s | %s | %s | %d ms |\n", engine.Engine, engine.State, cer, wer, engine.LatencyMS)
			}
			for _, engine := range result.Engines {
				if engine.CER == nil || engine.WER == nil {
					continue
				}
				refLen := len([]rune(ocr.NormalizeVisibleText(result.ReferenceText)))
				outLen := len([]rune(ocr.NormalizeVisibleText(engine.Text)))
				if *engine.CER > 1 || *engine.WER > 1 || (refLen > 0 && outLen > 2*refLen) {
					fmt.Fprintf(&b, "\n**Reference/scope review:** %s has %.2f%% CER and %.2f%% WER; normalized output is %d characters versus %d reference characters. Confirm that the reference covers the same pages/content as the input before interpreting this score.\n", engine.Engine, 100*(*engine.CER), 100*(*engine.WER), outLen, refLen)
					break
				}
			}
		} else if result.ReferenceText != "" {
			b.WriteString("\n### Engine comparison\n\nMetrics are withheld from aggregates until a matching second-review record confirms transcription and page coverage. Values in older reports, if present below, are historical and excluded from current aggregates.\n")
		}
		for _, skippedEngine := range result.SkippedEngines {
			fmt.Fprintf(&b, "\n- **Engine skipped:** %s\n", skippedEngine)
		}
		for _, engine := range result.Engines {
			fmt.Fprintf(&b, "\n### %s\n\n- **Job ID:** `%d`\n- **State:** %s\n- **Attempts:** %d\n- **Last attempt latency:** %d ms\n", engine.Engine, engine.JobID, engine.State, engine.Attempts, engine.LatencyMS)
			if engine.CER != nil {
				label := "CER"
				if result.ReferenceReviewStatus != "SECOND_REVIEW_COMPLETE" {
					label = "Historical CER (held out pending second review)"
				}
				fmt.Fprintf(&b, "- **%s:** %.2f%% (%.6f rate)\n", label, 100*(*engine.CER), *engine.CER)
			}
			if engine.WER != nil {
				label := "WER"
				if result.ReferenceReviewStatus != "SECOND_REVIEW_COMPLETE" {
					label = "Historical WER (held out pending second review)"
				}
				fmt.Fprintf(&b, "- **%s:** %.2f%% (%.6f rate)\n", label, 100*(*engine.WER), *engine.WER)
			}
			if engine.EvaluationError != "" {
				fmt.Fprintf(&b, "- **Scoring:** %s\n", engine.EvaluationError)
			}
			if engine.FailureReason != "" {
				fmt.Fprintf(&b, "- **Failure:** %s\n", engine.FailureReason)
			}
			writeAttemptHistory(&b, engine.QueuedAt, engine.AttemptHistory)
			if engine.OutputSHA256 != "" {
				fmt.Fprintf(&b, "- **Output SHA-256:** `%s`\n", engine.OutputSHA256)
			}
			if engine.RawFormat != "" {
				fmt.Fprintf(&b, "- **Raw format:** %s\n", engine.RawFormat)
			}
			if engine.TextFormat != "" {
				fmt.Fprintf(&b, "- **Extracted text format:** %s\n", engine.TextFormat)
			}
			if engine.Text != "" {
				if engine.Engine == "ocr/datalab-convert" {
					fmt.Fprintf(&b, "\n#### Extracted Markdown\n\n%s\n", engine.Text)
				} else {
					fmt.Fprintf(&b, "\n#### Extracted text\n\n%s\n", fencedText(engine.Text))
				}
			}
		}
	}
	if len(report.Skipped) > 0 {
		b.WriteString("\n---\n\n## Skipped entries\n")
		for _, entry := range report.Skipped {
			fmt.Fprintf(&b, "\n- %s", entry)
		}
		b.WriteByte('\n')
	}
	return []byte(b.String()), nil
}

type engineScoreAggregate struct {
	count  int
	cerSum float64
	werSum float64
}

func writeAttemptHistory(b *strings.Builder, queuedAt time.Time, attempts []ocr.AttemptReport) {
	if len(attempts) == 0 {
		return
	}
	fmt.Fprintf(b, "\n#### Queue and worker attempt history\n\nJob entered the PostgreSQL jobs queue at `%s`. Each attempt row shows which worker picked it up and what happened before any retry.\n\n| Attempt | Picked up by | Queued at | Picked up at | Queue wait | Last heartbeat | Lease expiry | Outcome | End/recovery | Failure reason |\n|---:|---|---|---|---:|---|---|---|---|---|\n", queuedAt.UTC().Format(time.RFC3339Nano))
	for _, attempt := range attempts {
		workerID := attempt.WorkerID
		if workerID == "" {
			workerID = "not recorded (before worker-ID migration)"
		}
		end := "—"
		if attempt.EndedAt != nil {
			end = attempt.EndedAt.UTC().Format(time.RFC3339Nano)
		} else if attempt.RecoveredAt != nil {
			end = "recovered " + attempt.RecoveredAt.UTC().Format(time.RFC3339Nano)
		}
		if attempt.DurationMS != nil {
			end += fmt.Sprintf(" (%d ms)", *attempt.DurationMS)
		}
		failure := attempt.FailureReason
		if failure == "" || failure == "None" {
			failure = "—"
		}
		fmt.Fprintf(b, "| %d | `%s` | %s | %s | %d ms | %s | %s | **%s** | %s | %s |\n", attempt.Number, markdownTableCell(workerID), attempt.QueuedAt.UTC().Format(time.RFC3339Nano), attempt.StartedAt.UTC().Format(time.RFC3339Nano), attempt.QueueWaitMS, attempt.LastHeartbeatAt.UTC().Format(time.RFC3339Nano), attempt.LeaseExpiresAt.UTC().Format(time.RFC3339Nano), attempt.Outcome, end, markdownTableCell(failure))
		if attempt.Outcome == "ABANDONED" {
			fmt.Fprintf(b, "\nAttempt %d was marked ABANDONED because its lease expired without a persisted outcome. This is a detected loss of ownership; the database cannot determine whether the cause was SIGKILL, a process pause, or a connection outage.\n", attempt.Number)
		}
	}
	b.WriteString("\n")
}

type batchRunLedgerRow struct {
	input     string
	runID     string
	reference string
	docling   string
	datalab   string
	outcome   string
	problems  []string
}

type batchRunOutcomes struct {
	pass       int
	review     int
	fail       int
	incomplete int
}

func buildBatchRunLedger(report batchReport) ([]batchRunLedgerRow, batchRunOutcomes, error) {
	rows := make([]batchRunLedgerRow, 0, len(report.Items))
	var counts batchRunOutcomes
	for _, item := range report.Items {
		row := batchRunLedgerRow{input: item.Input, runID: "—", reference: "NONE", docling: "MISSING", datalab: "MISSING", outcome: "INCOMPLETE"}
		if item.RunID != 0 {
			row.runID = strconv.FormatInt(item.RunID, 10)
		}
		if item.Error != "" {
			row.problems = append(row.problems, "batch: "+item.Error)
		}
		failed, incomplete, qualityReview := item.Error != "", item.RunID == 0 || len(item.Report) == 0, false
		var result ocr.Report
		if len(item.Report) > 0 {
			if err := json.Unmarshal(item.Report, &result); err != nil {
				return nil, counts, fmt.Errorf("read ledger report for %s: %w", item.Input, err)
			}
		}
		if item.Reference != "" {
			row.reference = "MISSING"
			if result.ReferenceJobID != 0 {
				row.reference = fmt.Sprintf("%s · %d attempt(s)", result.ReferenceState, result.ReferenceAttempts)
			}
			if result.ReferenceJobID == 0 || result.ReferenceState == "" {
				incomplete = true
			} else if result.ReferenceState == "FAILED" {
				failed = true
				row.problems = append(row.problems, "reference: "+result.ReferenceFailure)
			} else if result.ReferenceState != "COMPLETED" {
				incomplete = true
			}
			if result.ReferenceReviewStatus != "SECOND_REVIEW_COMPLETE" {
				qualityReview = true
				row.problems = append(row.problems, "reference: second review required for transcription and page coverage")
			}
		}
		engines := make(map[string]ocr.EngineReport, len(result.Engines))
		refChars := len([]rune(ocr.NormalizeVisibleText(result.ReferenceText)))
		for _, engine := range result.Engines {
			engines[engine.Engine] = engine
			if engine.EvaluationError != "" {
				if strings.HasPrefix(engine.EvaluationError, "second review required:") {
					qualityReview = true
					row.problems = append(row.problems, engine.Engine+" scoring held: second review pending")
				} else {
					failed = true
					row.problems = append(row.problems, engine.Engine+" scoring: "+engine.EvaluationError)
				}
			}
			if engine.CER != nil && engine.WER != nil {
				outChars := len([]rune(ocr.NormalizeVisibleText(engine.Text)))
				if *engine.CER > 1 || *engine.WER > 1 || (refChars > 0 && outChars > 2*refChars) {
					qualityReview = true
				}
			}
		}
		for _, engineName := range []string{"ocr/docling-rapidocr", "ocr/datalab-convert"} {
			engine, ok := engines[engineName]
			label := "MISSING"
			if ok {
				label = engine.State + " · " + strconv.FormatInt(engine.Attempts, 10) + " attempt(s)"
				if len(engine.AttemptHistory) > 0 && engine.AttemptHistory[len(engine.AttemptHistory)-1].WorkerID != "" {
					label += " · last worker " + engine.AttemptHistory[len(engine.AttemptHistory)-1].WorkerID
				}
				if engine.CER != nil && engine.WER != nil {
					label += fmt.Sprintf(" · CER %.2f%% / WER %.2f%%", 100*(*engine.CER), 100*(*engine.WER))
				}
				if engine.State == "FAILED" {
					failed = true
					row.problems = append(row.problems, engineName+": "+engine.FailureReason)
				} else if engine.State != "COMPLETED" {
					incomplete = true
				}
			} else if engineName == "ocr/datalab-convert" && isEngineSkipped(result.SkippedEngines, engineName) {
				label = "SKIPPED (format policy)"
			} else {
				incomplete = true
			}
			if engineName == "ocr/docling-rapidocr" {
				row.docling = label
			} else {
				row.datalab = label
			}
		}
		if failed {
			row.outcome = "FAIL"
			counts.fail++
		} else if incomplete {
			row.outcome = "INCOMPLETE"
			counts.incomplete++
			if len(row.problems) == 0 {
				row.problems = append(row.problems, "one or more expected jobs have no terminal result")
			}
		} else if qualityReview {
			row.outcome = "REVIEW"
			counts.review++
			row.problems = append(row.problems, "jobs completed, but CER/WER or output/reference length suggests checking reference scope/content")
		} else {
			row.outcome = "PASS"
			counts.pass++
		}
		rows = append(rows, row)
	}
	return rows, counts, nil
}

func isEngineSkipped(skipped []string, engine string) bool {
	for _, message := range skipped {
		if strings.Contains(message, engine+" skipped:") {
			return true
		}
	}
	return false
}

func markdownTableCell(value string) string {
	value = strings.ReplaceAll(value, "|", "\\|")
	return strings.NewReplacer("\n", " ", "\r", " ").Replace(value)
}

type batchScoreSummary struct {
	referenceJobs      int
	scoredItems        int
	scoredOutputs      int
	paired             int
	byEngine           map[string]engineScoreAggregate
	offlineByEngine    map[string]engineScoreAggregate
	offlineByItem      map[string]map[string]offlineRegradedScore
	regradedReferences map[string]string
	regradedInputs     int
	cerWins            [3]int // Docling, Datalab, tie
	werWins            [3]int
	referenceFlags     []string
	abandonedAttempts  int
	excludedScores     int
}

type offlineRegradedScore struct {
	cer         float64
	wer         float64
	originalCER float64
	originalWER float64
}

func summarizeBatchScores(report batchReport) (batchScoreSummary, error) {
	stats := batchScoreSummary{byEngine: make(map[string]engineScoreAggregate), offlineByEngine: make(map[string]engineScoreAggregate), offlineByItem: make(map[string]map[string]offlineRegradedScore), regradedReferences: make(map[string]string)}
	for _, item := range report.Items {
		if len(item.Report) == 0 {
			continue
		}
		var result ocr.Report
		if err := json.Unmarshal(item.Report, &result); err != nil {
			return stats, fmt.Errorf("summarize report for %s: %w", item.Input, err)
		}
		if result.ReferenceJobID != 0 && result.ReferenceState == "COMPLETED" {
			stats.referenceJobs++
		}
		referenceReviewApproved := result.ReferenceReviewStatus == "SECOND_REVIEW_COMPLETE"
		if result.ReferenceJobID != 0 && !referenceReviewApproved {
			stats.referenceFlags = append(stats.referenceFlags, fmt.Sprintf("`%s`: saved scores are held out because this run has no valid hash-matched second review", item.Input))
		}
		for _, attempt := range result.ReferenceHistory {
			if attempt.Outcome == "ABANDONED" {
				stats.abandonedAttempts++
			}
		}
		for _, engine := range result.Engines {
			for _, attempt := range engine.AttemptHistory {
				if attempt.Outcome == "ABANDONED" {
					stats.abandonedAttempts++
				}
			}
		}
		itemScores := make(map[string]ocr.EngineReport)
		savedOutputs := make(map[string]ocr.EngineReport)
		for _, engine := range result.Engines {
			if engine.Text != "" {
				savedOutputs[engine.Engine] = engine
			}
		}
		refChars := len([]rune(ocr.NormalizeVisibleText(result.ReferenceText)))
		referenceFlagAdded := false
		for _, engine := range result.Engines {
			if engine.CER == nil || engine.WER == nil {
				continue
			}
			if !referenceReviewApproved {
				stats.excludedScores++
				continue
			}
			outChars := len([]rune(ocr.NormalizeVisibleText(engine.Text)))
			suspicious := *engine.CER > 1 || *engine.WER > 1 || (refChars > 0 && outChars > 2*refChars)
			if suspicious {
				stats.excludedScores++
				if !referenceFlagAdded {
					stats.referenceFlags = append(stats.referenceFlags, fmt.Sprintf("`%s` (%s): CER %.2f%%, WER %.2f%%; %d output characters vs %d reference characters", item.Input, engine.Engine, 100*(*engine.CER), 100*(*engine.WER), outChars, refChars))
					referenceFlagAdded = true
				}
				continue
			}
			agg := stats.byEngine[engine.Engine]
			agg.count++
			agg.cerSum += *engine.CER
			agg.werSum += *engine.WER
			stats.byEngine[engine.Engine] = agg
			itemScores[engine.Engine] = engine
			stats.scoredOutputs++
		}
		if len(itemScores) > 0 {
			stats.scoredItems++
		}
		currentReferencePath := findBatchReference(report.InputFolder, item.Input)
		if currentReferencePath != "" {
			currentReference, readErr := os.ReadFile(currentReferencePath)
			if readErr == nil && (ocr.NormalizeVisibleText(string(currentReference)) != ocr.NormalizeVisibleText(result.ReferenceText) || !referenceReviewApproved) {
				approved, reviewErr := ocr.ReferenceReviewApproved(currentReferencePath, currentReference)
				if reviewErr != nil {
					stats.referenceFlags = append(stats.referenceFlags, fmt.Sprintf("`%s`: current reference review metadata is invalid: %v", item.Input, reviewErr))
					continue
				}
				if !approved {
					stats.referenceFlags = append(stats.referenceFlags, fmt.Sprintf("`%s`: current reference has no matching second-review record; offline re-score withheld", item.Input))
					continue
				}
				updated := make(map[string]offlineRegradedScore)
				for engineName, engine := range savedOutputs {
					cer, wer, scoreErr := ocr.Score(string(currentReference), engine.Text)
					if scoreErr != nil {
						continue
					}
					var originalCER, originalWER float64
					if engine.CER != nil && engine.WER != nil {
						originalCER, originalWER = *engine.CER, *engine.WER
					}
					updated[engineName] = offlineRegradedScore{cer: cer, wer: wer, originalCER: originalCER, originalWER: originalWER}
				}
				if len(updated) > 0 {
					stats.offlineByItem[item.Input] = updated
					stats.regradedReferences[item.Input] = filepath.Base(currentReferencePath)
					stats.regradedInputs++
				}
			}
		}
		doc, hasDoc := itemScores["ocr/docling-rapidocr"]
		data, hasData := itemScores["ocr/datalab-convert"]
		if hasDoc && hasData {
			stats.paired++
			stats.cerWins[compareMetric(*doc.CER, *data.CER)]++
			stats.werWins[compareMetric(*doc.WER, *data.WER)]++
		}
	}
	for _, itemScores := range stats.offlineByItem {
		for engineName, score := range itemScores {
			agg := stats.offlineByEngine[engineName]
			agg.count++
			agg.cerSum += score.cer
			agg.werSum += score.wer
			stats.offlineByEngine[engineName] = agg
		}
	}
	return stats, nil
}

func compareMetric(docling, datalab float64) int {
	if docling < datalab {
		return 0
	}
	if docling > datalab {
		return 1
	}
	return 2
}

func fencedText(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "text\n" + text + "\n" + fence
}

func findBatchReference(folder, input string) string {
	stem := strings.TrimSuffix(input, filepath.Ext(input))
	stems := []string{stem}
	if prefix, _, found := strings.Cut(stem, "_"); found && prefix != "" {
		stems = append(stems, prefix)
	}
	refDir := strings.TrimSpace(os.Getenv("OCR_REFERENCES_DIR"))
	if refDir == "" {
		refDir = filepath.Join("testdata", "ocr-references")
	}
	dirs := []string{folder}
	if abs, err := filepath.Abs(refDir); err == nil {
		dirs = append(dirs, abs)
	}
	for _, dir := range dirs {
		for _, candidate := range stems {
			for _, name := range []string{candidate + "-reference.txt", candidate + "-reference.md", candidate + ".reference.txt", candidate + ".reference.md"} {
				path := filepath.Join(dir, name)
				if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
					return path
				}
			}
		}
	}
	return ""
}

func writeBatchReport(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0750); err != nil {
		return fmt.Errorf("create report folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".netforge-batch-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("publish combined report: %w", err)
	}
	return nil
}

func runOCRBenchmark(ctx context.Context, args []string) error {
	if len(args) != 4 {
		return errors.New("usage: netforge ocr-benchmark <input-folder> <image-filename> <reference-file> <output-folder>")
	}
	if err := checkOCRPrerequisites(); err != nil {
		return err
	}
	repo, db, err := NewPostgresRepo()
	if err != nil {
		return err
	}
	defer db.Close()
	runID, err := ocr.Submit(ctx, repo, args[0], args[1], args[2])
	if err != nil {
		return err
	}
	fmt.Printf("Accepted OCR run %d\n", runID)
	if err := ocr.Execute(ctx, repo, runID, args[3], ocr.DefaultEngines()); err != nil {
		return fmt.Errorf("OCR run %d: %w; resume with: netforge ocr-resume %d <output-folder>", runID, err, runID)
	}
	fmt.Printf("OCR report: %s\n", filepath.Join(args[3], strconv.FormatInt(runID, 10), "report.json"))
	return nil
}

func resumeOCRBenchmark(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: netforge ocr-resume <run-id> <output-folder>")
	}
	runID, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || runID <= 0 {
		return errors.New("run ID must be a positive whole number")
	}
	repo, db, err := NewPostgresRepo()
	if err != nil {
		return err
	}
	defer db.Close()
	jobs, err := repo.FindByRunID(ctx, runID)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if j.CurrentState == job.Waiting || j.CurrentState == job.Stalled || j.CurrentState == job.Running {
			if err := checkOCRJobPrerequisites(jobs); err != nil {
				return err
			}
			break
		}
	}
	if err := ocr.Execute(ctx, repo, runID, args[1], ocr.DefaultEngines()); err != nil {
		return err
	}
	fmt.Printf("OCR report: %s\n", filepath.Join(args[1], args[0], "report.json"))
	return nil
}

func checkOCRJobPrerequisites(jobs []*job.Job) error {
	needDocling, needDatalab := false, false
	for _, current := range jobs {
		if current.CurrentState != job.Waiting && current.CurrentState != job.Stalled && current.CurrentState != job.Running {
			continue
		}
		needDocling = needDocling || current.Type == "ocr/docling-rapidocr"
		needDatalab = needDatalab || current.Type == "ocr/datalab-convert"
	}
	if needDatalab && strings.TrimSpace(os.Getenv("DATALAB_API_KEY")) == "" {
		return errors.New("DATALAB_API_KEY is required because a Datalab job is unfinished")
	}
	if needDocling {
		binary := os.Getenv("DOCLING_BINARY")
		if binary == "" {
			binary = "docling"
		}
		if _, err := exec.LookPath(binary); err != nil {
			return fmt.Errorf("Docling executable %q is unavailable for an unfinished job: %w", binary, err)
		}
	}
	return nil
}

func checkOCRPrerequisites() error {
	if strings.TrimSpace(os.Getenv("DATALAB_API_KEY")) == "" {
		return errors.New("DATALAB_API_KEY is required before running OCR jobs")
	}
	binary := os.Getenv("DOCLING_BINARY")
	if binary == "" {
		binary = "docling"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return fmt.Errorf("Docling executable %q is unavailable: %w", binary, err)
	}
	return nil
}

func checkOCRBatchPrerequisites(inputs []string) error {
	if len(inputs) == 0 {
		return errors.New("no OCR inputs were selected")
	}
	binary := os.Getenv("DOCLING_BINARY")
	if binary == "" {
		binary = "docling"
	}
	if _, err := exec.LookPath(binary); err != nil {
		return fmt.Errorf("Docling executable %q is unavailable: %w", binary, err)
	}
	needsDatalab := false
	for _, input := range inputs {
		if !strings.EqualFold(filepath.Ext(input), ".txt") {
			needsDatalab = true
			break
		}
	}
	if needsDatalab && strings.TrimSpace(os.Getenv("DATALAB_API_KEY")) == "" {
		return errors.New("DATALAB_API_KEY is required because the batch contains non-TXT inputs")
	}
	return nil
}

func showOCRReport(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: netforge ocr-report <run-id>")
	}
	runID, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || runID <= 0 {
		return errors.New("run ID must be a positive whole number")
	}
	repo, db, err := NewPostgresRepo()
	if err != nil {
		return err
	}
	defer db.Close()
	report, err := repo.FindOCRReport(ctx, runID)
	if err != nil {
		return err
	}
	fmt.Println(string(report))
	return nil
}

func runOCRIntake(args []string) error {
	if len(args) != 2 {
		return errors.New("usage: netforge ocr-intake <input-folder> <image-filename>")
	}
	path, err := ocr.ScanInputFolder(args[0], args[1])
	if err != nil {
		return fmt.Errorf("OCR intake failed: %w", err)
	}
	fmt.Printf("Accepted PNG: %s\n", path)
	return nil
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
