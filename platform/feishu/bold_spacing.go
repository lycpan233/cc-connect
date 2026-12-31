package feishu

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// spaceBoldMarkers adds the space Feishu needs to recognize some ** markers.
// CommonMark ignores a closing ** that sits between punctuation and a letter,
// and an opening ** that sits between a letter and punctuation, so Chinese text
// such as "**结论：**正常" shows the asterisks. Code is left unchanged.
func spaceBoldMarkers(md string) string {
	if !strings.Contains(md, "**") {
		return md
	}
	lines := strings.Split(md, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if fence != "" {
			if strings.HasPrefix(trimmed, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			continue
		}
		lines[i] = spaceBoldMarkersInLine(line)
	}
	return strings.Join(lines, "\n")
}

func spaceBoldMarkersInLine(line string) string {
	var spaces []int // byte offsets that need a space, ascending
	open := -1
	for i := 0; i < len(line); {
		switch line[i] {
		case '\\':
			i += 2
		case '`':
			n := markerRunLength(line[i:], '`')
			i += n
			if end := closingBacktickRun(line[i:], n); end >= 0 {
				i += end
			}
		case '*':
			n := markerRunLength(line[i:], '*')
			start, end := i, i+n
			i = end
			if n != 2 {
				continue
			}
			before, _ := utf8.DecodeLastRuneInString(line[:start])
			after, _ := utf8.DecodeRuneInString(line[end:])
			if open < 0 {
				if end < len(line) && !unicode.IsSpace(after) {
					open = start
				}
				continue
			}
			if unicode.IsSpace(before) {
				// Cannot close; it may open a new span instead.
				if end < len(line) && !unicode.IsSpace(after) {
					open = start
				}
				continue
			}
			if open > 0 {
				outer, _ := utf8.DecodeLastRuneInString(line[:open])
				inner, _ := utf8.DecodeRuneInString(line[open+2:])
				if boldMarkerNeedsSpace(inner, outer) {
					spaces = append(spaces, open)
				}
			}
			if end < len(line) && boldMarkerNeedsSpace(before, after) {
				spaces = append(spaces, end)
			}
			open = -1
		default:
			i++
		}
	}
	if len(spaces) == 0 {
		return line
	}
	var b strings.Builder
	last := 0
	for _, at := range spaces {
		b.WriteString(line[last:at])
		b.WriteByte(' ')
		last = at
	}
	b.WriteString(line[last:])
	return b.String()
}

// boldMarkerNeedsSpace reports whether a ** with inner on its bold side and
// outer on the other side is not recognized as a marker.
func boldMarkerNeedsSpace(inner, outer rune) bool {
	return (unicode.IsPunct(inner) || unicode.IsSymbol(inner)) &&
		!unicode.IsSpace(outer) && !unicode.IsPunct(outer)
}

func markerRunLength(s string, marker byte) int {
	n := 0
	for n < len(s) && s[n] == marker {
		n++
	}
	return n
}

// closingBacktickRun returns the offset just past the next run of exactly n
// backticks, or -1.
func closingBacktickRun(s string, n int) int {
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		run := markerRunLength(s[i:], '`')
		i += run
		if run == n {
			return i
		}
	}
	return -1
}
