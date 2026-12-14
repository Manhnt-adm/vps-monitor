package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSelfUpdate_ValidUpdate(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "vps-agent")
	oldBytes := []byte("old-binary-v2.0.0")
	newBytes := []byte("new-binary-v2.1.0")
	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write initial exe: %v", err)
	}

	sum := sha256.Sum256(newBytes)
	sumHex := hex.EncodeToString(sum[:])
	assetName := fmt.Sprintf("vps-agent-linux-%s", runtime.GOARCH)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", sumHex, assetName)
		case "/" + assetName:
			_, _ = w.Write(newBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var states []string
	var execCalled bool
	var execExe string

	cfg := UpdateConfig{
		Repo:         "Manhnt-adm/vps-monitor",
		BaseURL:      srv.URL,
		ExePath:      exePath,
		RestartDelay: 1 * time.Millisecond,
		VerifyVersionFn: func(ctx context.Context, binPath, expectedVersion string) error {
			if expectedVersion != "v2.1.0" {
				return fmt.Errorf("unexpected expectedVersion %q", expectedVersion)
			}
			if _, err := os.Stat(binPath); err != nil {
				return err
			}
			return nil
		},
		ExecFn: func(exe string, argv, envv []string) error {
			execCalled = true
			execExe = exe
			return nil
		},
	}

	err := SelfUpdate(context.Background(), cfg, "v2.1.0", "v2.0.0", func(state, errMsg string) {
		states = append(states, state)
		if errMsg != "" {
			t.Errorf("unexpected error message in state %q: %s", state, errMsg)
		}
	})
	if err != nil {
		t.Fatalf("SelfUpdate() error = %v", err)
	}

	if !execCalled || execExe != exePath {
		t.Fatalf("ExecFn called=%v exe=%q, want true & %q", execCalled, execExe, exePath)
	}
	wantStates := []string{"downloading", "verifying", "restarting"}
	if strings.Join(states, ",") != strings.Join(wantStates, ",") {
		t.Fatalf("states = %v, want %v", states, wantStates)
	}

	gotExe, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read swapped exe: %v", err)
	}
	if string(gotExe) != string(newBytes) {
		t.Fatalf("exe content = %q, want %q", gotExe, newBytes)
	}

	gotBak, err := os.ReadFile(exePath + ".bak")
	if err != nil {
		t.Fatalf("read bak: %v", err)
	}
	if string(gotBak) != string(oldBytes) {
		t.Fatalf("bak content = %q, want %q", gotBak, oldBytes)
	}

	markerBytes, err := os.ReadFile(filepath.Join(dir, ".updating"))
	if err != nil {
		t.Fatalf("read .updating marker: %v", err)
	}
	var marker updateMarker
	if err := json.Unmarshal(markerBytes, &marker); err != nil {
		t.Fatalf("unmarshal .updating: %v", err)
	}
	if marker.PrevVersion != "v2.0.0" || marker.TargetVersion != "v2.1.0" || marker.Attempts != 1 {
		t.Fatalf("unexpected marker: %+v", marker)
	}

	if err := clearUpdateMarkerAt(exePath); err != nil {
		t.Fatalf("clearUpdateMarkerAt() error = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".updating")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".updating still exists after ClearUpdateMarker")
	}
	if _, err := os.Stat(exePath + ".bak"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".bak still exists after ClearUpdateMarker")
	}
}

func TestSelfUpdate_BadSHA256Rejected(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "vps-agent")
	oldBytes := []byte("old-binary-v2.0.0")
	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write initial exe: %v", err)
	}

	assetName := fmt.Sprintf("vps-agent-linux-%s", runtime.GOARCH)
	badHex := strings.Repeat("0", 64)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", badHex, assetName)
		case "/" + assetName:
			_, _ = w.Write([]byte("tampered-binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	execCalled := false
	cfg := UpdateConfig{
		BaseURL: srv.URL,
		ExePath: exePath,
		ExecFn: func(exe string, argv, envv []string) error {
			execCalled = true
			return nil
		},
	}

	err := SelfUpdate(context.Background(), cfg, "v2.1.0", "v2.0.0", nil)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("SelfUpdate() error = %v, want sha256 mismatch", err)
	}
	if execCalled {
		t.Fatal("ExecFn must not be called on SHA-256 mismatch")
	}
	gotExe, _ := os.ReadFile(exePath)
	if string(gotExe) != string(oldBytes) {
		t.Fatalf("exe was modified on failed update")
	}
	if _, err := os.Stat(filepath.Join(dir, ".vps-agent.new")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".vps-agent.new was not cleaned up")
	}
}

func TestSelfUpdate_RejectsDowngradeAndInvalidTag(t *testing.T) {
	tests := []struct {
		name    string
		target  string
		current string
		wantErr string
	}{
		{name: "downgrade", target: "v2.0.0", current: "v2.1.0", wantErr: "not newer"},
		{name: "same version", target: "v2.1.0", current: "v2.1.0", wantErr: "not newer"},
		{name: "missing v prefix", target: "2.1.0", current: "v2.0.0", wantErr: "invalid release tag"},
		{name: "path traversal", target: "../v2.1.0", current: "v2.0.0", wantErr: "invalid release tag"},
		{name: "empty tag", target: "", current: "v2.0.0", wantErr: "invalid release tag"},
		{name: "shell injection", target: "v2.1.0;id", current: "v2.0.0", wantErr: "invalid release tag"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := SelfUpdate(context.Background(), UpdateConfig{}, tc.target, tc.current, nil)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("SelfUpdate(%q, %q) error = %v, want substring %q", tc.target, tc.current, err, tc.wantErr)
			}
		})
	}
}

func TestSelfUpdate_ExecFailureRollsBack(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "vps-agent")
	oldBytes := []byte("old-binary-v2.0.0")
	newBytes := []byte("new-binary-v2.1.0")
	if err := os.WriteFile(exePath, oldBytes, 0o755); err != nil {
		t.Fatalf("write initial exe: %v", err)
	}

	sum := sha256.Sum256(newBytes)
	sumHex := hex.EncodeToString(sum[:])
	assetName := fmt.Sprintf("vps-agent-linux-%s", runtime.GOARCH)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/checksums.txt":
			fmt.Fprintf(w, "%s  %s\n", sumHex, assetName)
		case "/" + assetName:
			_, _ = w.Write(newBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := UpdateConfig{
		BaseURL:      srv.URL,
		ExePath:      exePath,
		RestartDelay: 1 * time.Millisecond,
		VerifyVersionFn: func(ctx context.Context, binPath, expectedVersion string) error {
			return nil
		},
		ExecFn: func(exe string, argv, envv []string) error {
			return errors.New("simulated exec failure")
		},
	}

	err := SelfUpdate(context.Background(), cfg, "v2.1.0", "v2.0.0", nil)
	if err == nil || !strings.Contains(err.Error(), "exec new binary") {
		t.Fatalf("SelfUpdate() error = %v, want exec new binary error", err)
	}

	gotExe, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read rolled-back exe: %v", err)
	}
	if string(gotExe) != string(oldBytes) {
		t.Fatalf("exe after exec failure = %q, want %q", gotExe, oldBytes)
	}
	if _, err := os.Stat(filepath.Join(dir, ".updating")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".updating marker should be removed after exec rollback")
	}
}

func TestCheckPendingUpdateRollback(t *testing.T) {
	dir := t.TempDir()
	exePath := filepath.Join(dir, "vps-agent")
	bakPath := exePath + ".bak"
	markerPath := filepath.Join(dir, ".updating")

	if err := os.WriteFile(exePath, []byte("broken-v2.1.0"), 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}
	if err := os.WriteFile(bakPath, []byte("good-v2.0.0"), 0o755); err != nil {
		t.Fatalf("write bak: %v", err)
	}
	initialMarker, _ := json.Marshal(updateMarker{
		PrevVersion:   "v2.0.0",
		TargetVersion: "v2.1.0",
		Attempts:      1,
	})
	if err := os.WriteFile(markerPath, initialMarker, 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}

	execCalled := false
	mockExec := func(exe string, argv, envv []string) error {
		execCalled = true
		return nil
	}

	// First startup after swap: attempts increments from 1 -> 2, no rollback yet.
	if err := checkPendingUpdateRollbackAt(exePath, "v2.1.0", mockExec); err != nil {
		t.Fatalf("first checkPendingUpdateRollbackAt error = %v", err)
	}
	if execCalled {
		t.Fatal("should not rollback on attempt 1")
	}

	// Second startup (crash loop): attempts == 2 >= 2, restores .bak and re-execs.
	if err := checkPendingUpdateRollbackAt(exePath, "v2.1.0", mockExec); err != nil {
		t.Fatalf("second checkPendingUpdateRollbackAt error = %v", err)
	}
	if !execCalled {
		t.Fatal("expected ExecFn to be called on rollback (attempts >= 2)")
	}
	gotExe, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatalf("read restored exe: %v", err)
	}
	if string(gotExe) != "good-v2.0.0" {
		t.Fatalf("restored exe = %q, want %q", gotExe, "good-v2.0.0")
	}
	if _, err := os.Stat(markerPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".updating marker should be removed after rollback")
	}
}
