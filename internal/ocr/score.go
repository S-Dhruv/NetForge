package ocr

import (
	"errors"
	"regexp"
	"strings"
)

var markdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
var markdownAutolink = regexp.MustCompile(`<((?:https?://|mailto:)[^ >]+)>`)
var markdownEscape = regexp.MustCompile(`\\([[:punct:]])`)

// visibleText keeps the clickable label, never the hidden Markdown URL target.
func visibleText(input string) string {
	input = markdownLink.ReplaceAllString(input, "$1")
	input = markdownAutolink.ReplaceAllString(input, "$1")
	input = markdownEscape.ReplaceAllString(input, "$1")
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "#> ")
		line = strings.TrimPrefix(line, "- ")
		lines[i] = line
	}
	return strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
}

// NormalizeVisibleText returns the text units used by CER/WER scoring. It
// removes Markdown link destinations, formatting markers, and extra spacing.
func NormalizeVisibleText(input string) string { return visibleText(input) }

// Score computes case-sensitive edit rates after the documented visible-text normalization.
func Score(reference, output string) (float64, float64, error) {
	ref := visibleText(reference)
	if ref == "" {
		return 0, 0, errors.New("reference has no visible text")
	}
	got := visibleText(output)
	refChars, gotChars := []rune(ref), []rune(got)
	if len(refChars) > 20000 || len(gotChars) > 20000 {
		return 0, 0, errors.New("visible text exceeds the 20,000-character scoring limit")
	}
	refWords, gotWords := strings.Fields(ref), strings.Fields(got)
	cer := float64(editDistance(refChars, gotChars)) / float64(len(refChars))
	wer := float64(editDistance(refWords, gotWords)) / float64(len(refWords))
	return cer, wer, nil
}

func editDistance[T comparable](a, b []T) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, x := range a {
		curr := make([]int, len(b)+1)
		curr[0] = i + 1
		for j, y := range b {
			cost := 0
			if x != y {
				cost = 1
			}
			curr[j+1] = min(curr[j]+1, prev[j+1]+1, prev[j]+cost)
		}
		prev = curr
	}
	return prev[len(b)]
}
