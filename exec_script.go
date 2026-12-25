package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const atsExecScriptFilename = "0.cfg"
const atsExecConsoleCommand = "exec /home/" + atsExecScriptFilename

func stripCfgNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

// BuildATSExecScript formats a batch of ATS console commands with a clean [ATSLiveWeather]
// echo banner so every action is clearly tagged inside ATS's console and game.log.txt.
func BuildATSExecScript(summary string, cmds []string) string {
	var b strings.Builder
	if cleanSummary := stripCfgNewlines(summary); cleanSummary != "" {
		safeSummary := strings.ReplaceAll(cleanSummary, `"`, `'`)
		b.WriteString(fmt.Sprintf("echo \"[ATSLiveWeather] %s\"\n", safeSummary))
	}
	for _, cmd := range cmds {
		trimmed := stripCfgNewlines(cmd)
		if trimmed == "" {
			continue
		}
		safeCmd := strings.ReplaceAll(trimmed, `"`, `'`)
		b.WriteString(fmt.Sprintf("echo \"[ATSLiveWeather] > %s\"\n", safeCmd))
		b.WriteString(trimmed)
		b.WriteByte('\n')
	}
	return b.String()
}

// WriteATSExecScript writes ats_lw.cfg into ATS's /home/ directory (Documents\American Truck Simulator\).
func WriteATSExecScript(summary string, cmds []string) (string, error) {
	homeDir := detectATSHomeDir()
	if homeDir == "" {
		return "", fmt.Errorf("could not locate ATS Documents folder")
	}
	if err := os.MkdirAll(homeDir, 0755); err != nil {
		return "", err
	}
	dst := filepath.Join(homeDir, atsExecScriptFilename)
	content := BuildATSExecScript(summary, cmds)
	if err := os.WriteFile(dst, []byte(content), 0644); err != nil {
		return "", err
	}
	return dst, nil
}
