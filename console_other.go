//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

var consoleMu sync.Mutex

func IsATSFocused() bool {
	out, err := exec.Command("xdotool", "getactivewindow", "getwindowname").Output()
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(out)), "american truck simulator")
}

func FocusATSWindow() bool {
	if IsATSFocused() {
		return true
	}
	_ = exec.Command("xdotool", "search", "--name", "American Truck Simulator", "windowactivate").Run()
	time.Sleep(300 * time.Millisecond)
	return IsATSFocused()
}

func SendATSConsoleBatch(summary string, cmds []string, autoFocus bool, heavyTextureDelay bool) error {
	if len(cmds) == 0 {
		return nil
	}
	consoleMu.Lock()
	defer consoleMu.Unlock()

	if _, err := WriteATSExecScript(summary, cmds); err != nil {
		return fmt.Errorf("failed to write %s: %w", atsExecScriptFilename, err)
	}
	if _, err := exec.LookPath("xdotool"); err != nil {
		return errors.New("xdotool is required for live console control on Linux")
	}
	if !IsATSFocused() {
		if !autoFocus || !FocusATSWindow() {
			return errors.New("ATS window is not focused")
		}
	}
	preFrame := ReadLiveSCSTelemetry()
	if !preFrame.Connected {
		return errors.New("ATS telemetry not active yet")
	}
	if preFrame.Paused {
		return errors.New("ATS is paused or console is already open")
	}

	if err := exec.Command("xdotool", "key", "grave").Run(); err != nil {
		return err
	}
	time.Sleep(240 * time.Millisecond)

	if err := exec.Command("xdotool", "type", "--delay", "24", atsExecConsoleCommand).Run(); err != nil {
		return err
	}
	time.Sleep(90 * time.Millisecond)
	if err := exec.Command("xdotool", "key", "Return").Run(); err != nil {
		return err
	}
	if heavyTextureDelay {
		time.Sleep(2000 * time.Millisecond)
	} else {
		time.Sleep(450 * time.Millisecond)
	}
	return exec.Command("xdotool", "key", "grave").Run()
}

func OpenBrowser(rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "http://") {
		return
	}
	cmd := exec.Command("xdg-open", trimmed)
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}

func OpenFolder(path string) {
	cmd := exec.Command("xdg-open", path)
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}
