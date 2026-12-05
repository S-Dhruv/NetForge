package ocr

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const (
	maxInputBytes          = 10 * 1024 * 1024
	maxInputPixels         = 16_000_000
	maxOfficeExpandedBytes = 50 * 1024 * 1024
)

// ScanInputFolder checks one named PNG directly inside an input folder.
func ScanInputFolder(folder, filename string) (string, error) {
	if folder == "" {
		return "", fmt.Errorf("input folder is required")
	}
	if !filepath.IsLocal(filename) || filename == "." || filepath.Base(filename) != filename {
		return "", fmt.Errorf("provide a filename without a folder path")
	}

	folderPath, err := filepath.Abs(folder)
	if err != nil {
		return "", fmt.Errorf("resolve input folder: %w", err)
	}
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		return "", fmt.Errorf("read input folder: %w", err)
	}
	for _, entry := range entries {
		if entry.Name() != filename {
			continue
		}
		if !entry.Type().IsRegular() {
			return "", fmt.Errorf("%q must be a regular file", filename)
		}
		path := filepath.Join(folderPath, filename)
		if err := validatePNG(path); err != nil {
			return "", fmt.Errorf("%q: %w", filename, err)
		}
		return path, nil
	}
	return "", fmt.Errorf("%q was not found in input folder %q", filename, folder)
}

// ScanBatchFolder returns supported top-level inputs in stable name order.
// Reference sidecars are excluded; unsupported files are left for the caller to report.
func ScanBatchFolder(folder string) ([]string, []string, error) {
	if strings.TrimSpace(folder) == "" {
		return nil, nil, fmt.Errorf("input folder is required")
	}
	folderPath, err := filepath.Abs(folder)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve input folder: %w", err)
	}
	entries, err := os.ReadDir(folderPath)
	if err != nil {
		return nil, nil, fmt.Errorf("read input folder: %w", err)
	}
	var inputs, skipped []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if isReferenceName(name) {
			continue
		}
		if !entry.Type().IsRegular() {
			skipped = append(skipped, name+": not a regular file")
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".png", ".jpg", ".jpeg", ".pdf", ".doc", ".docx", ".ppt", ".pptx", ".txt":
			inputs = append(inputs, filepath.Join(folderPath, name))
		default:
			skipped = append(skipped, name+": unsupported extension")
		}
	}
	if len(inputs) == 0 {
		return nil, skipped, fmt.Errorf("no supported input files in %q", folder)
	}
	return inputs, skipped, nil
}

func isReferenceName(name string) bool {
	lower := strings.ToLower(name)
	return strings.Contains(lower, "-reference.") || strings.Contains(lower, ".reference.") || strings.HasSuffix(lower, "-reference.txt")
}

// ReadBatchInput enforces the shared size limit and validates raster headers.
func ReadBatchInput(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect input: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("input must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(data) == 0 || len(data) > maxInputBytes {
		return nil, fmt.Errorf("input is empty or exceeds the 10 MiB limit")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		cfg, e := png.DecodeConfig(bytes.NewReader(data))
		if e != nil {
			return nil, fmt.Errorf("invalid PNG: %w", e)
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxInputPixels/cfg.Height {
			return nil, fmt.Errorf("PNG dimensions exceed 16 megapixels")
		}
		if _, e = png.Decode(bytes.NewReader(data)); e != nil {
			return nil, fmt.Errorf("invalid PNG: %w", e)
		}
	case ".jpg", ".jpeg":
		cfg, e := jpeg.DecodeConfig(bytes.NewReader(data))
		if e != nil {
			return nil, fmt.Errorf("invalid JPEG: %w", e)
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxInputPixels/cfg.Height {
			return nil, fmt.Errorf("JPEG dimensions exceed 16 megapixels")
		}
		if _, e = jpeg.Decode(bytes.NewReader(data)); e != nil {
			return nil, fmt.Errorf("invalid JPEG: %w", e)
		}
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			return nil, fmt.Errorf("file extension is .pdf but content is not a PDF")
		}
	case ".doc", ".ppt":
		if len(data) < 8 || !bytes.Equal(data[:8], []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}) {
			return nil, fmt.Errorf("file extension %s requires a legacy Office compound document", filepath.Ext(path))
		}
	case ".docx", ".pptx":
		if err := validateOfficeZip(path, data); err != nil {
			return nil, err
		}
	case ".txt":
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return nil, fmt.Errorf("TXT input must be valid UTF-8 text without NUL bytes")
		}
	}
	return data, nil
}

func validateOfficeZip(path string, data []byte) error {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid Office ZIP container: %w", err)
	}
	var expanded uint64
	entries := make(map[string]bool, len(r.File))
	for _, file := range r.File {
		name := filepath.ToSlash(file.Name)
		if strings.HasPrefix(name, "/") || strings.Contains(name, "../") || name == ".." {
			return fmt.Errorf("Office container has an unsafe entry path")
		}
		entries[name] = true
		expanded += file.UncompressedSize64
		if expanded > maxOfficeExpandedBytes {
			return fmt.Errorf("Office container expands beyond the 50 MiB safety limit")
		}
		if file.UncompressedSize64 > 0 && file.CompressedSize64 == 0 || file.CompressedSize64 > 0 && file.UncompressedSize64/file.CompressedSize64 > 200 {
			return fmt.Errorf("Office container has a suspicious compression ratio")
		}
	}
	if !entries["[Content_Types].xml"] {
		return fmt.Errorf("Office ZIP is missing [Content_Types].xml")
	}
	if strings.EqualFold(filepath.Ext(path), ".docx") && !entries["word/document.xml"] {
		return fmt.Errorf("DOCX container is missing word/document.xml")
	}
	if strings.EqualFold(filepath.Ext(path), ".pptx") && !entries["ppt/presentation.xml"] {
		return fmt.Errorf("PPTX container is missing ppt/presentation.xml")
	}
	return nil
}

func validatePNG(path string) error {
	_, err := readValidatedPNG(path)
	return err
}

func readValidatedPNG(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect input: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("input must be a regular file")
	}
	if info.Size() > maxInputBytes {
		return nil, fmt.Errorf("file exceeds the 10 MiB limit")
	}

	// Keep the read bounded even if the file grows after the size check.
	data, err := io.ReadAll(io.LimitReader(file, maxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read input: %w", err)
	}
	if len(data) > maxInputBytes {
		return nil, fmt.Errorf("file exceeds the 10 MiB limit")
	}

	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("invalid PNG: %w", err)
	}
	// Check dimensions before decoding allocates memory for the pixels.
	if config.Width < 1 || config.Height < 1 || config.Width > maxInputPixels/config.Height {
		return nil, fmt.Errorf("PNG dimensions %dx%d exceed the 16 megapixel limit or are invalid", config.Width, config.Height)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("invalid PNG: %w", err)
	}
	return data, nil
}
