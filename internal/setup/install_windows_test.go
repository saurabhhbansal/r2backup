//go:build windows

package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPlaceExeReplacesAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "r2b.exe")
	if err := os.WriteFile(to, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := placeExe([]byte("new"), to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
	if fileExists(to + ".new") {
		t.Fatal("left the staging file behind")
	}
}

func TestPlaceExeReplacesARunningProgram(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "r2b.exe")
	src, err := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Skip("no ping.exe to run:", err)
	}
	if err := os.WriteFile(to, src, 0o755); err != nil {
		t.Fatal(err)
	}
	// A running program cannot be overwritten on Windows, only renamed.
	cmd := exec.Command(to, "-n", "30", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if err := placeExe([]byte("new"), to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != "new" {
		t.Fatalf("got %q", b)
	}
	if !fileExists(to + ".old") {
		t.Fatal("the running copy was not moved aside")
	}
}

func TestEmbeddedIconIsUsable(t *testing.T) {
	if iconHandle(32) == 0 {
		t.Fatal("the embedded icon did not load")
	}
}

// Uninstalling while a backup runs: the backup is stopped, so what it held
// open can be deleted, rather than the removal giving up halfway.
func TestStopRunningEndsProgramsFromTheInstallFolder(t *testing.T) {
	dir := t.TempDir()
	ping, err := exec.LookPath("ping")
	if err != nil {
		t.Skip("no ping.exe to stand in for a backup")
	}
	data, err := os.ReadFile(ping)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "r2b.exe")
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-n", "60", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	found := false
	for _, pid := range processesIn(dir) {
		found = found || pid == uint32(cmd.Process.Pid)
	}
	if !found {
		t.Fatal("processesIn did not find the program running from the folder")
	}
	stopRunning(dir, 10*time.Second)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the program from the install folder is still running")
	}
	if err := removeAllRetrying(dir, 5*time.Second); err != nil {
		t.Fatalf("folder not removable after stopping: %v", err)
	}
	if processesIn(filepath.Dir(os.Args[0])) == nil {
		t.Error("processesIn did not find this test itself")
	}
}
