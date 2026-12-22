// Carrying the folder from one command to the next, for "rsd shell". The computer being
// helped adds the few lines needed, so its window shows only what the helper typed.
package main

import "strings"

const folderMark = "__rsd_folder__"

func quoteSh(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// PowerShell takes typographic quotes as quotes too.
var quoteForPowerShell = strings.NewReplacer("'", "''", "\u2018", "\u2018\u2018", "\u2019", "\u2019\u2019",
	"\u201a", "\u201a\u201a", "\u201b", "\u201b\u201b")

func quotePowerShell(s string) string { return "'" + quoteForPowerShell.Replace(s) + "'" }

// inFolder wraps a command so that it runs in folder and then prints mark and where it ended up.
func inFolder(shell, folder, command, mark string) string {
	if shell == "powershell" {
		where := "$HOME"
		if folder != "" {
			where = quotePowerShell(folder)
		}
		return "Set-Location -LiteralPath " + where + "\n$rsdOk = $true\ntry {\n" + command +
			"\n$rsdOk = $?\n} finally {\n\"`n" + mark + "$((Get-Location).ProviderPath)\"\n}\n" +
			"if (-not $rsdOk) { if ($LASTEXITCODE) { exit $LASTEXITCODE }; exit 1 }"
	}
	where := `"$HOME"`
	if folder != "" {
		where = quoteSh(folder)
	}
	// The trap still reports the folder when the command itself calls exit.
	return "trap 'printf \"\\n" + mark + "%s\" \"$PWD\"' EXIT\ncd " + where + "\n" + command
}

// outcome splits what was printed into the command's output and the folder it left off in.
func outcome(mark, stdout string) (output, folder string) {
	at := strings.LastIndex(stdout, mark)
	if at < 0 {
		return stdout, ""
	}
	output = strings.TrimSuffix(strings.TrimSuffix(stdout[:at], "\n"), "\r")
	return output, strings.TrimSpace(stdout[at+len(mark):])
}
