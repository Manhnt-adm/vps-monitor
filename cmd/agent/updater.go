package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/martin/vps-monitor/internal/protocol"
)

const (
	defaultUpdateRepo   = "Manhnt-adm/vps-monitor"
	maxChecksumsSize    = 64 * 1024
	maxBinarySize       = 50 * 1024 * 1024
	downloadTimeout     = 120 * time.Second
	verifyTimeout       = 5 * time.Second
	defaultRestartDelay = 300 * time.Millisecond
)

// UpdateConfig configures a SelfUpdate invocation.
type UpdateConfig struct {
	Repo            string
	BaseURL         string // Test-only override; production always uses GitHub Releases.
	ExePath         string // Test-only override; defaults to os.Executable().
	AssetOS         string // Defaults to "linux".
	Arch            string // Defaults to runtime.GOARCH.
	HTTPClient      *http.Client
	ExecFn          func(exe string, argv []string, envv []string) error
	VerifyVersionFn func(ctx context.Context, binPath, expectedVersion string) error
	RestartDelay    time.Duration
}

type updateMarker struct {
	PrevVersion   string `json:"prev_version"`
	TargetVersion string `json:"target_version"`
	Attempts      int    `json:"attempts"`
}

// SelfUpdate downloads, verifies, swaps, and re-execs the agent binary for targetVersion.
// It never accepts a download URL from external commands; URLs are always built from GitHub Releases.
func SelfUpdate(ctx context.Context, cfg UpdateConfig, targetVersion, currentVersion string, onStatus func(state, errMsg string)) error {
	targetVersion = strings.TrimSpace(targetVersion)
	if !protocol.IsValidReleaseTag(targetVersion) {
		return fmt.Errorf("invalid release tag %q", targetVersion)
	}
	if protocol.CompareSemver(targetVersion, currentVersion) <= 0 {
		return fmt.Errorf("target version %s is not newer than current version %s", targetVersion, currentVersion)
	}

	emit := func(state, errMsg string) {
		if onStatus != nil {
			onStatus(state, errMsg)
		}
	}

	repo := strings.TrimSpace(cfg.Repo)
	if repo == "" {
		repo = defaultUpdateRepo
	}
	assetOS := strings.TrimSpace(cfg.AssetOS)
	if assetOS == "" {
		assetOS = "linux"
	}
	arch := strings.TrimSpace(cfg.Arch)
	if arch == "" {
		arch = runtime.GOARCH
	}
	assetName := fmt.Sprintf("vps-agent-%s-%s", assetOS, arch)

	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = fmt.Sprintf("https://github.com/%s/releases/download/%s", repo, targetVersion)
	}

	exePath, err := resolveExePath(cfg.ExePath)
	if err != nil {
		return fmt.Errorf("resolve executable path: %w", err)
	}
	exeDir := filepath.Dir(exePath)
	newPath := filepath.Join(exeDir, ".vps-agent.new")
	bakPath := exePath + ".bak"
	markerPath := filepath.Join(exeDir, ".updating")

	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: downloadTimeout}
	}

	emit("downloading", "")

	dlCtx, dlCancel := context.WithTimeout(ctx, downloadTimeout)
	defer dlCancel()

	checksumsBytes, err := fetchLimited(dlCtx, client, baseURL+"/checksums.txt", maxChecksumsSize)
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	expectedSum, err := parseChecksums(checksumsBytes, assetName)
	if err != nil {
		return fmt.Errorf("parse checksums.txt: %w", err)
	}

	actualSum, err := downloadFileWithSHA256(dlCtx, client, baseURL+"/"+assetName, newPath, maxBinarySize)
	if err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("download %s: %w", assetName, err)
	}

	emit("verifying", "")

	if subtle.ConstantTimeCompare(actualSum, expectedSum) != 1 {
		_ = os.Remove(newPath)
		return fmt.Errorf("sha256 mismatch for %s", assetName)
	}
	if err := os.Chmod(newPath, 0o755); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("chmod new binary: %w", err)
	}

	verifyFn := cfg.VerifyVersionFn
	if verifyFn == nil {
		verifyFn = verifyBinaryVersion
	}
	vCtx, vCancel := context.WithTimeout(ctx, verifyTimeout)
	defer vCancel()
	if err := verifyFn(vCtx, newPath, targetVersion); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("verify new binary version: %w", err)
	}

	// Atomic swap: exe -> exe.bak, new -> exe.
	_ = os.Remove(bakPath)
	if err := os.Rename(exePath, bakPath); err != nil {
		_ = os.Remove(newPath)
		return fmt.Errorf("backup current binary: %w", err)
	}
	if err := os.Rename(newPath, exePath); err != nil {
		_ = os.Rename(bakPath, exePath)
		_ = os.Remove(newPath)
		return fmt.Errorf("swap new binary: %w", err)
	}

	markerData, err := json.Marshal(updateMarker{
		PrevVersion:   currentVersion,
		TargetVersion: targetVersion,
		Attempts:      1,
	})
	if err != nil {
		_ = os.Rename(bakPath, exePath)
		return fmt.Errorf("marshal update marker: %w", err)
	}
	if err := os.WriteFile(markerPath, markerData, 0o600); err != nil {
		_ = os.Rename(bakPath, exePath)
		return fmt.Errorf("write update marker: %w", err)
	}

	emit("restarting", "")

	delay := cfg.RestartDelay
	if delay <= 0 {
		delay = defaultRestartDelay
	}
	select {
	case <-ctx.Done():
		// Proceed to exec or let caller handle shutdown; do not leave broken state.
	case <-time.After(delay):
	}

	execFn := cfg.ExecFn
	if execFn == nil {
		execFn = execSelf
	}
	if err := execFn(exePath, os.Args, os.Environ()); err != nil {
		_ = os.Rename(bakPath, exePath)
		_ = os.Remove(markerPath)
		return fmt.Errorf("exec new binary: %w", err)
	}
	return nil
}

// CheckPendingUpdateRollback checks for an unfinished update marker on startup.
// If attempts >= 2, it restores the .bak binary and re-execs the previous version.
func CheckPendingUpdateRollback(currentVersion string) error {
	exePath, err := resolveExePath("")
	if err != nil {
		return err
	}
	return checkPendingUpdateRollbackAt(exePath, currentVersion, execSelf)
}

func checkPendingUpdateRollbackAt(exePath, currentVersion string, execFn func(string, []string, []string) error) error {
	exeDir := filepath.Dir(exePath)
	markerPath := filepath.Join(exeDir, ".updating")
	bakPath := exePath + ".bak"

	data, err := os.ReadFile(markerPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read update marker: %w", err)
	}

	var marker updateMarker
	if err := json.Unmarshal(data, &marker); err != nil {
		_ = os.Remove(markerPath)
		return fmt.Errorf("corrupt update marker removed: %w", err)
	}

	if marker.Attempts >= 2 {
		if _, statErr := os.Stat(bakPath); statErr != nil {
			_ = os.Remove(markerPath)
			return fmt.Errorf("rollback backup missing (%s): %w", bakPath, statErr)
		}
		failedPath := exePath + ".failed"
		_ = os.Remove(failedPath)
		_ = os.Rename(exePath, failedPath)
		if err := os.Rename(bakPath, exePath); err != nil {
			return fmt.Errorf("restore backup binary: %w", err)
		}
		_ = os.Remove(failedPath)
		_ = os.Remove(markerPath)
		if execFn != nil {
			if err := execFn(exePath, os.Args, os.Environ()); err != nil {
				return fmt.Errorf("exec rolled-back binary: %w", err)
			}
		}
		return nil
	}

	marker.Attempts++
	updated, err := json.Marshal(marker)
	if err != nil {
		return fmt.Errorf("marshal update marker: %w", err)
	}
	if err := os.WriteFile(markerPath, updated, 0o600); err != nil {
		return fmt.Errorf("update marker attempts: %w", err)
	}
	return nil
}

// ClearUpdateMarker removes .updating, .bak, and any leftover .vps-agent.new after a healthy WS frame.
func ClearUpdateMarker() error {
	exePath, err := resolveExePath("")
	if err != nil {
		return err
	}
	return clearUpdateMarkerAt(exePath)
}

func clearUpdateMarkerAt(exePath string) error {
	exeDir := filepath.Dir(exePath)
	paths := []string{
		filepath.Join(exeDir, ".updating"),
		exePath + ".bak",
		filepath.Join(exeDir, ".vps-agent.new"),
	}
	var firstErr error
	for _, p := range paths {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func resolveExePath(override string) (string, error) {
	if p := strings.TrimSpace(override); p != "" {
		return filepath.Abs(p)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		return resolved, nil
	}
	return exe, nil
}

func fetchLimited(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response exceeds %d byte limit", limit)
	}
	return data, nil
}

func downloadFileWithSHA256(ctx context.Context, client *http.Client, rawURL, destPath string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected HTTP status %d", resp.StatusCode)
	}

	f, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	hasher := sha256.New()
	written, err := io.Copy(io.MultiWriter(f, hasher), io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if written > limit {
		return nil, fmt.Errorf("binary exceeds %d byte limit", limit)
	}
	if err := f.Sync(); err != nil {
		return nil, err
	}
	return hasher.Sum(nil), nil
}

func parseChecksums(data []byte, assetName string) ([]byte, error) {
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sumHex := fields[0]
		name := strings.TrimPrefix(fields[1], "*")
		if name == assetName || filepath.Base(name) == assetName {
			sum, err := hex.DecodeString(sumHex)
			if err != nil || len(sum) != sha256.Size {
				return nil, fmt.Errorf("invalid sha256 hex for %s", assetName)
			}
			return sum, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("checksum entry for %s not found", assetName)
}

func verifyBinaryVersion(ctx context.Context, binPath, expectedVersion string) error {
	cmd := exec.CommandContext(ctx, binPath, "--version")
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("run --version: %w", err)
	}
	got := strings.TrimSpace(string(out))
	if got != expectedVersion {
		return fmt.Errorf("version output %q does not match %q", got, expectedVersion)
	}
	return nil
}
