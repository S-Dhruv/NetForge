package ocr

import (
	"html"
	"regexp"
	"strings"
)

var (
	tableBlock = regexp.MustCompile(`(?is)<table\b[^>]*>(.*?)</table\s*>`)
	rowBlock   = regexp.MustCompile(`(?is)<tr\b[^>]*>(.*?)</tr\s*>`)
	cellBlock  = regexp.MustCompile(`(?is)<t[hd]\b[^>]*>(.*?)</t[hd]\s*>`)
	tagBlock   = regexp.MustCompile(`(?is)<\s*/?\s*[a-z][a-z0-9-]*(?:\s+[^<>]*?)?\s*/?>`)
	spaceBlock = regexp.MustCompile(`[\t\r ]+`)
	blankLines = regexp.MustCompile(`\n{3,}`)
)

// htmlToMarkdown converts HTML fragments commonly embedded in provider
// Markdown into readable Markdown, especially table markup.
func htmlToMarkdown(input string) string {
	input = tableBlock.ReplaceAllStringFunc(input, func(table string) string {
		inner := tableBlock.FindStringSubmatch(table)[1]
		rows := rowBlock.FindAllStringSubmatch(inner, -1)
		if len(rows) == 0 {
			return stripHTML(inner)
		}
		var out strings.Builder
		for rowIndex, row := range rows {
			cells := cellBlock.FindAllStringSubmatch(row[1], -1)
			if len(cells) == 0 {
				continue
			}
			out.WriteString("| ")
			for i, cell := range cells {
				if i > 0 {
					out.WriteString(" | ")
				}
				text := strings.ReplaceAll(stripHTML(cell[1]), "|", "\\|")
				out.WriteString(text)
			}
			out.WriteString(" |\n")
			if rowIndex == 0 {
				out.WriteString("|")
				for range cells {
					out.WriteString(" --- |")
				}
				out.WriteByte('\n')
			}
		}
		return strings.TrimRight(out.String(), "\n")
	})
	// Keep explicit links as Markdown rather than discarding the href.
	link := regexp.MustCompile(`(?is)<a\b[^>]*href=["']([^"']+)["'][^>]*>(.*?)</a\s*>`)
	input = link.ReplaceAllStringFunc(input, func(tag string) string {
		parts := link.FindStringSubmatch(tag)
		return "[" + stripHTML(parts[2]) + "](" + html.UnescapeString(parts[1]) + ")"
	})
	for level := 1; level <= 6; level++ {
		input = regexp.MustCompile(`(?i)<h`+string(rune('0'+level))+`\b[^>]*>`).ReplaceAllString(input, strings.Repeat("#", 7-level)+" ")
	}
	for _, pair := range [][2]string{{"(?i)<br\\s*/?>", "\n"}, {"(?i)</p\\s*>", "\n\n"}, {"(?i)</div\\s*>", "\n"}, {"(?i)<li\\b[^>]*>", "\n- "}, {"(?i)</li\\s*>", ""}, {"(?i)</h[1-6]\\s*>", "\n\n"}, {"(?i)<strong\\b[^>]*>", "**"}, {"(?i)</strong\\s*>", "**"}, {"(?i)<b\\b[^>]*>", "**"}, {"(?i)</b\\s*>", "**"}, {"(?i)<em\\b[^>]*>", "*"}, {"(?i)</em\\s*>", "*"}, {"(?i)<i\\b[^>]*>", "*"}, {"(?i)</i\\s*>", "*"}} {
		input = regexp.MustCompile(pair[0]).ReplaceAllString(input, pair[1])
	}
	input = stripHTML(input)
	input = html.UnescapeString(input)
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = spaceBlock.ReplaceAllString(input, " ")
	input = blankLines.ReplaceAllString(input, "\n\n")
	return strings.TrimSpace(input)
}

func stripHTML(input string) string {
	return tagBlock.ReplaceAllString(input, "")
}
