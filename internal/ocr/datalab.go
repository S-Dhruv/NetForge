package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type temporaryError struct{ err error }

func (e temporaryError) Error() string { return e.err.Error() }
func (e temporaryError) Unwrap() error { return e.err }
func IsTemporary(err error) bool       { var target temporaryError; return errors.As(err, &target) }

const (
	defaultDatalabURL = "https://www.datalab.to"
	datalabMode       = "balanced"
	maxPolls          = 300
)

// Datalab submits the image to Datalab Convert and polls for Markdown output.
type Datalab struct {
	BaseURL            string
	APIKey             string
	HTTPClient         *http.Client
	PollInterval       time.Duration
	Mode               string
	AllowedResultHosts []string
}

func NewDatalab(apiKey string) *Datalab {
	return &Datalab{
		BaseURL:      defaultDatalabURL,
		APIKey:       apiKey,
		HTTPClient:   &http.Client{Timeout: 60 * time.Second},
		PollInterval: 300 * time.Millisecond,
		Mode:         datalabMode,
	}
}

func NewDatalabFromEnv() *Datalab {
	d := NewDatalab(os.Getenv("DATALAB_API_KEY"))
	for _, host := range strings.Split(os.Getenv("DATALAB_RESULT_HOSTS"), ",") {
		host = strings.ToLower(strings.TrimSpace(host))
		if host != "" {
			d.AllowedResultHosts = append(d.AllowedResultHosts, host)
		}
	}
	return d
}

func (d *Datalab) Name() string { return "datalab-convert" }

func (d *Datalab) Extract(ctx context.Context, imagePath string) (Result, error) {
	if strings.TrimSpace(d.APIKey) == "" {
		return Result{}, fmt.Errorf("DATALAB_API_KEY is not set")
	}
	if strings.TrimSpace(imagePath) == "" {
		return Result{}, fmt.Errorf("Datalab image path is empty")
	}
	base, err := url.Parse(d.baseURL())
	if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil {
		return Result{}, fmt.Errorf("Datalab base URL must be an HTTPS URL without user information")
	}
	image, err := os.Open(imagePath)
	if err != nil {
		return Result{}, fmt.Errorf("open Datalab input: %w", err)
	}
	defer image.Close()

	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	if err := form.WriteField("mode", d.Mode); err != nil {
		return Result{}, fmt.Errorf("set Datalab mode: %w", err)
	}
	if err := form.WriteField("output_format", "markdown"); err != nil {
		return Result{}, fmt.Errorf("set Datalab output format: %w", err)
	}
	if err := form.WriteField("exact_transcription", "true"); err != nil {
		return Result{}, fmt.Errorf("set Datalab transcription mode: %w", err)
	}
	contentType := mime.TypeByExtension(filepath.Ext(imagePath))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{
		"name":     "file",
		"filename": filepath.Base(imagePath),
	}))
	header.Set("Content-Type", contentType)
	part, err := form.CreatePart(header)
	if err != nil {
		return Result{}, fmt.Errorf("create Datalab file field: %w", err)
	}
	if _, err := io.Copy(part, image); err != nil {
		return Result{}, fmt.Errorf("write Datalab image: %w", err)
	}
	if err := form.Close(); err != nil {
		return Result{}, fmt.Errorf("finish Datalab request: %w", err)
	}

	endpoint, err := url.JoinPath(strings.TrimRight(d.baseURL(), "/"), "/api/v1/convert")
	if err != nil {
		return Result{}, fmt.Errorf("build Datalab endpoint: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Result{}, fmt.Errorf("create Datalab request: %w", err)
	}
	request.Header.Set("Content-Type", form.FormDataContentType())
	request.Header.Set("X-API-Key", d.APIKey)

	response, err := d.client().Do(request)
	if err != nil {
		return Result{}, fmt.Errorf("submit Datalab conversion: %w", err)
	}
	submissionBody, err := readSuccessfulBody(response)
	if err != nil {
		return Result{}, fmt.Errorf("submit Datalab conversion: %w", err)
	}

	var submission datalabResponse
	if err := json.Unmarshal(submissionBody, &submission); err != nil {
		return Result{}, fmt.Errorf("decode Datalab submission: %w", err)
	}
	if submission.Success != nil && !*submission.Success {
		return Result{}, datalabFailure(submission)
	}
	if submission.Status == "complete" {
		if submission.ResultURL != "" {
			return d.readResultURL(ctx, submission.ResultURL)
		}
		return resultFromDatalab(submissionBody, submission)
	}
	if strings.TrimSpace(submission.RequestCheckURL) == "" {
		return Result{}, fmt.Errorf("Datalab submission returned no request check URL")
	}
	if err := d.validateCheckURL(submission.RequestCheckURL); err != nil {
		return Result{}, err
	}

	return d.poll(ctx, submission.RequestCheckURL)
}

func (d *Datalab) poll(ctx context.Context, checkURL string) (Result, error) {
	interval := d.PollInterval
	if interval <= 0 {
		interval = 300 * time.Millisecond
	}
	for attempt := 0; attempt < maxPolls; attempt++ {
		if err := wait(ctx, interval); err != nil {
			return Result{}, err
		}
		if interval < time.Second {
			interval = time.Duration(float64(interval) * 1.15)
			if interval > time.Second {
				interval = time.Second
			}
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, checkURL, nil)
		if err != nil {
			return Result{}, fmt.Errorf("create Datalab result request: %w", err)
		}
		request.Header.Set("X-API-Key", d.APIKey)
		response, err := d.client().Do(request)
		if err != nil {
			return Result{}, fmt.Errorf("poll Datalab result: %w", err)
		}
		resultBody, err := readSuccessfulBody(response)
		if err != nil {
			return Result{}, fmt.Errorf("poll Datalab result: %w", err)
		}

		var result datalabResponse
		if err := json.Unmarshal(resultBody, &result); err != nil {
			return Result{}, fmt.Errorf("decode Datalab result: %w", err)
		}
		if result.Success != nil && !*result.Success || result.Status == "failed" {
			return Result{}, datalabFailure(result)
		}
		if result.Status == "complete" {
			if result.ResultURL != "" {
				return d.readResultURL(ctx, result.ResultURL)
			}
			return resultFromDatalab(resultBody, result)
		}
	}
	return Result{}, temporaryError{fmt.Errorf("Datalab conversion did not complete after %d checks", maxPolls)}
}

func (d *Datalab) readResultURL(ctx context.Context, resultURL string) (Result, error) {
	parsed, err := url.Parse(resultURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || (parsed.Port() != "" && parsed.Port() != "443") || !d.approvedResultHost(parsed.Hostname()) {
		return Result{}, fmt.Errorf("Datalab returned an invalid result URL")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, resultURL, nil)
	if err != nil {
		return Result{}, fmt.Errorf("create Datalab result download: %w", err)
	}
	// Datalab's result URL is signed; do not forward the API key to its host.
	response, err := d.client().Do(request)
	if err != nil {
		return Result{}, fmt.Errorf("download Datalab result: %w", err)
	}
	resultBody, err := readSuccessfulBody(response)
	if err != nil {
		return Result{}, fmt.Errorf("download Datalab result: %w", err)
	}
	var result datalabResponse
	if err := json.Unmarshal(resultBody, &result); err != nil {
		return Result{}, fmt.Errorf("decode Datalab downloaded result: %w", err)
	}
	return resultFromDatalab(resultBody, result)
}

func resultFromDatalab(raw []byte, response datalabResponse) (Result, error) {
	if response.Success != nil && !*response.Success || response.Status == "failed" {
		return Result{}, datalabFailure(response)
	}
	if strings.TrimSpace(response.Markdown) == "" {
		return Result{}, fmt.Errorf("Datalab returned empty Markdown")
	}
	return Result{Format: "json", Raw: raw, Text: htmlToMarkdown(response.Markdown)}, nil
}

func datalabFailure(response datalabResponse) error {
	if strings.TrimSpace(response.Error) == "" {
		return fmt.Errorf("Datalab conversion failed")
	}
	return fmt.Errorf("Datalab conversion failed: %s", response.Error)
}

func (d *Datalab) validateCheckURL(checkURL string) error {
	parsed, err := url.Parse(checkURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || (parsed.Port() != "" && parsed.Port() != "443") {
		return fmt.Errorf("Datalab returned an invalid request check URL")
	}
	base, err := url.Parse(d.baseURL())
	if err != nil || parsed.Host != base.Host {
		return fmt.Errorf("Datalab request check URL has an unexpected host")
	}
	return nil
}

func (d *Datalab) baseURL() string {
	if strings.TrimSpace(d.BaseURL) == "" {
		return defaultDatalabURL
	}
	return strings.TrimRight(d.BaseURL, "/")
}

func (d *Datalab) approvedResultHost(host string) bool {
	base, err := url.Parse(d.baseURL())
	if err != nil {
		return false
	}
	if strings.EqualFold(host, base.Hostname()) {
		return true
	}
	for _, approved := range d.AllowedResultHosts {
		if strings.EqualFold(host, approved) {
			return true
		}
	}
	return false
}

func (d *Datalab) client() *http.Client {
	client := &http.Client{Timeout: 60 * time.Second}
	if d.HTTPClient != nil {
		*client = *d.HTTPClient
	}
	previousCheck := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return fmt.Errorf("Datalab redirect limit exceeded")
		}
		if req.URL.Scheme != "https" || req.URL.User != nil || (req.URL.Port() != "" && req.URL.Port() != "443") || !d.approvedResultHost(req.URL.Hostname()) {
			return fmt.Errorf("Datalab redirect target is not an approved HTTPS host")
		}
		if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			req.Header.Del("X-API-Key")
		}
		if previousCheck != nil {
			return previousCheck(req, via)
		}
		return nil
	}
	return client
}

func readSuccessfulBody(response *http.Response) ([]byte, error) {
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 32<<20))
	if err != nil {
		return nil, fmt.Errorf("read HTTP response: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		detail := strings.TrimSpace(string(body))
		if len(detail) > 4000 {
			detail = detail[:4000] + "…[truncated]"
		}
		message := fmt.Sprintf("HTTP status %s", response.Status)
		if detail != "" {
			message += ": " + detail
		}
		if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= http.StatusInternalServerError {
			return nil, temporaryError{errors.New(message)}
		}
		return nil, errors.New(message)
	}
	return body, nil
}

func wait(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type datalabResponse struct {
	Status          string `json:"status"`
	PageCount       int    `json:"page_count"`
	Success         *bool  `json:"success"`
	Error           string `json:"error"`
	Markdown        string `json:"markdown"`
	RequestCheckURL string `json:"request_check_url"`
	ResultURL       string `json:"result_url"`
}
