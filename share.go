// The message the person sends to their helper.
package main

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func shareMessage(code string, links ...string) string {
	base, _, _ := strings.Cut(links[0], pinMark)
	return strings.Join(links, "\n") + "\n" +
		"Code: " + code + "\n" +
		"Instructions: " + base + "/agent.md\n"
}

// clipboards lists the programs that can copy, by system.
var clipboards = map[string][][]string{
	"windows": {{"clip.exe"}},
	"darwin":  {{"pbcopy"}},
	"linux":   {{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}},
}

// copyText puts text on the clipboard. It reports false where that is not possible.
func copyText(text string) bool {
	for _, command := range clipboards[runtime.GOOS] {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		cmd := exec.CommandContext(ctx, command[0], command[1:]...)
		cmd.Stdin = strings.NewReader(text)
		err := cmd.Run()
		cancel()
		if err == nil {
			return true
		}
	}
	return false
}
