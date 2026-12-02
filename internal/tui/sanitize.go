package tui

import "strings"

func Sanitize(input string, ascii bool, maxRunes int) string {
	var output strings.Builder
	for _, r := range input {
		if output.Len() >= maxRunes || r == '\x1b' || (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f {
			continue
		}
		if ascii && (r < 0x20 || r > 0x7e) {
			output.WriteByte('?')
			continue
		}
		output.WriteRune(r)
	}
	return output.String()
}
