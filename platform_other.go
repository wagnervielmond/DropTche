//go:build !windows

package main

func runTray(hostURL, receivedDir string, onQuit func()) {
	// Tray is Windows-only; non-Windows platforms run headless in terminal.
}

func notifyTray(title, message string) {}

func isAutostartEnabled() bool { return false }

func setAutostart(enabled bool) error { return nil }

func runAsWindowsService(startFn func() error, stopFn func()) (bool, error) {
	return false, nil
}
