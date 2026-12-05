package ocr

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testResponse(status int, body any) *http.Response {
	data, _ := json.Marshal(body)
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(string(data))), Header: make(http.Header)}
}

func TestDatalabConvertPollAndSignedResult(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Logf("mock HTTP call: method=%s url=%s apiKeyPresent=%t", r.Method, r.URL, r.Header.Get("X-API-Key") != "")
		switch r.URL.Path {
		case "/api/v1/convert":
			if r.Header.Get("X-API-Key") != "test-key" {
				t.Error("submit missing API key")
			}
			if err := r.ParseMultipartForm(1024); err != nil {
				t.Error(err)
			}
			files := r.MultipartForm.File["file"]
			if len(files) != 1 {
				t.Fatalf("uploaded file count=%d; want 1", len(files))
			}
			if got := files[0].Header.Get("Content-Type"); got != "image/png" {
				t.Errorf("uploaded file Content-Type=%q; want image/png", got)
			}
			if r.FormValue("mode") != "lite" || r.FormValue("output_format") != "markdown" || r.FormValue("exact_transcription") != "true" {
				t.Errorf("wrong form settings: %#v", r.Form)
			}
			t.Logf("submit request fields: mode=%q output_format=%q exact_transcription=%q fileName=%q fileContentType=%q; response status=processing", r.FormValue("mode"), r.FormValue("output_format"), r.FormValue("exact_transcription"), files[0].Filename, files[0].Header.Get("Content-Type"))
			return testResponse(200, map[string]any{"status": "processing", "request_check_url": "https://datalab.test/api/v1/convert/123"}), nil
		case "/api/v1/convert/123":
			if r.Header.Get("X-API-Key") != "test-key" {
				t.Error("poll missing API key")
			}
			t.Log("poll response: status=complete signed result URL supplied")
			return testResponse(200, map[string]any{"status": "complete", "success": true, "result_url": "https://signed.test/download"}), nil
		case "/download":
			if r.Header.Get("X-API-Key") != "" {
				t.Error("API key sent to signed result URL")
			}
			t.Log("signed download request: API key absent; response contains Markdown")
			return testResponse(200, map[string]any{"status": "complete", "success": true, "markdown": "# Hello"}), nil
		default:
			return testResponse(404, map[string]any{}), nil
		}
	})
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, []byte("fake image"), 0600); err != nil {
		t.Fatal(err)
	}
	client := NewDatalab("test-key")
	client.BaseURL = "https://datalab.test"
	client.AllowedResultHosts = []string{"signed.test"}
	client.HTTPClient = &http.Client{Transport: transport}
	client.PollInterval = time.Millisecond
	client.Mode = "lite"
	t.Logf("call Extract(imagePath=%q mode=%q); test file bytes=%d", path, client.Mode, len("fake image"))
	result, err := client.Extract(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "# Hello" || result.Format != "json" {
		t.Fatalf("result: %+v", result)
	}
	t.Logf("Extract output: format=%q rawBytes=%d text=%q error=<nil>; PASS", result.Format, len(result.Raw), result.Text)
}

func TestDatalabServerErrorIsRetryable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image.png")
	if err := os.WriteFile(path, []byte("fake image"), 0600); err != nil {
		t.Fatal(err)
	}
	client := NewDatalab("test-key")
	client.BaseURL = "https://datalab.test"
	client.HTTPClient = &http.Client{Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
		t.Log("mock HTTP response: status=503 Service Unavailable")
		return testResponse(http.StatusServiceUnavailable, map[string]any{"error": "unavailable"}), nil
	})}
	t.Logf("call Extract(imagePath=%q); API key present but never logged", path)
	_, err := client.Extract(context.Background(), path)
	if !IsTemporary(err) {
		t.Fatalf("expected retryable server failure, got %v", err)
	}
	t.Logf("Extract output: retryable=true error=%v; PASS", err)
}
