package main

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

var (
	xmlBlock  = regexp.MustCompile(`(?s)<Objs [^>]*>.*?</Objs>`)
	xmlString = regexp.MustCompile(`(?s)<S S="[A-Za-z]+">(.*?)</S>`)
	xmlEscape = regexp.MustCompile(`_x([0-9A-Fa-f]{4})_`)
)

// plainErrors turns the XML that PowerShell writes its errors as, when they are not
// going to a screen, back into the text a person would have seen.
func plainErrors(stderr string) string {
	if !strings.Contains(stderr, "#< CLIXML") {
		return stderr
	}
	stderr = strings.ReplaceAll(strings.ReplaceAll(stderr, "#< CLIXML\r\n", ""), "#< CLIXML\n", "")
	return xmlBlock.ReplaceAllStringFunc(stderr, func(block string) string {
		var text strings.Builder
		for _, part := range xmlString.FindAllStringSubmatch(block, -1) {
			text.WriteString(xmlEscape.ReplaceAllStringFunc(html.UnescapeString(part[1]), func(code string) string {
				n, _ := strconv.ParseUint(code[2:6], 16, 32)
				return string(rune(n))
			}))
		}
		return strings.ReplaceAll(text.String(), "\r\n", "\n")
	})
}
