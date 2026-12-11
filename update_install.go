package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
)

type installJob struct {
	Restart      bool
	Stage        string
	Target       string
	Result       string
	ArtifactSize int64
	SHA256       string
	Version      string
}

func executablePath() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func updateFile(target, suffix string) string {
	return filepath.Join(filepath.Dir(target), "."+filepath.Base(target)+".cove-"+suffix)
}

func copyExecutable(source, dir string, mode os.FileMode) (string, error) {
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.CreateTemp(dir, ".cove-copy-*")
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(out, in)
	chmodErr := out.Chmod(mode.Perm())
	syncErr := out.Sync()
	closeErr := out.Close()
	if err := errors.Join(copyErr, chmodErr, syncErr, closeErr); err != nil {
		os.Remove(out.Name())
		return "", err
	}
	return out.Name(), nil
}

func startInstall(job installJob) (*os.File, error) {
	info, err := os.Stat(job.Target)
	if err != nil {
		return nil, err
	}
	lock := updateFile(job.Target, "install-lock")
	if err := os.Mkdir(lock, 0700); err != nil {
		return nil, fmt.Errorf("could not lock installation: %w", err)
	}
	started := false
	defer func() {
		if !started {
			os.Remove(lock)
		}
	}()
	helper := updateFile(job.Target, "helper")
	if runtime.GOOS == "windows" {
		helper += ".exe"
	}
	copied, err := copyExecutable(job.Target, filepath.Dir(job.Target), info.Mode())
	if err != nil {
		return nil, err
	}
	defer os.Remove(copied)
	if err := os.Rename(copied, helper); err != nil {
		return nil, err
	}
	parent, child, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	jobFile := filepath.Join(lock, "job.json")
	defer func() {
		if !started {
			os.Remove(jobFile)
		}
	}()
	data, err := json.Marshal(job)
	if err != nil {
		child.Close()
		return nil, err
	}
	if err := os.WriteFile(jobFile, data, 0600); err != nil {
		child.Close()
		return nil, err
	}
	cmd := exec.Command(helper, "update-helper", jobFile, strconv.Itoa(os.Getpid()))
	cmd.Stdin = parent
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	configureInstaller(cmd)
	if err := cmd.Start(); err != nil {
		child.Close()
		return nil, err
	}
	started = true
	go cmd.Wait()
	return child, nil
}

func installer(jobFile, pid string) (result error) {
	// Open the parent handle before reading its approval. On Windows the final
	// rename also provides a bounded retry if the image is still being unmapped.
	wait, err := installerParent(pid)
	if err != nil {
		return err
	}
	defer wait.close()
	data, err := os.ReadFile(jobFile)
	if err != nil {
		return err
	}
	var job installJob
	if err := json.Unmarshal(data, &job); err != nil {
		return err
	}
	if !filepath.IsAbs(job.Target) || !filepath.IsAbs(job.Stage) ||
		jobFile != filepath.Join(updateFile(job.Target, "install-lock"), "job.json") ||
		filepath.Dir(job.Stage) != filepath.Dir(job.Target) || filepath.Base(job.Stage) == filepath.Base(job.Target) {
		return errors.New("invalid installation job paths")
	}
	defer os.Remove(filepath.Dir(jobFile))
	defer os.Remove(jobFile)
	defer os.Remove(job.Stage)
	defer func() {
		status := updateStatus{Phase: "installed", Available: job.Version}
		if result == nil {
			slog.Info("executable replaced", "target", job.Target, "version", job.Version, "restart_required", !job.Restart)
		} else {
			status.Phase = "error"
			status.Error = "Installation failed. See the installer log."
			slog.Error("install update", "error", result, "target", job.Target)
		}
		if job.Result != "" {
			result = errors.Join(result, storeInstallResult(job.Result, status))
		}
	}()
	approval, err := io.ReadAll(io.LimitReader(os.Stdin, 2))
	if err != nil || string(approval) != "1" {
		return errors.New("installation cancelled before shutdown")
	}
	if err := wait.wait(); err != nil {
		return err
	}
	if err := applyInstall(job); err != nil {
		return err
	}
	if !job.Restart {
		return nil
	}
	cmd := exec.Command(job.Target)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	configureInstaller(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("installed executable but could not restart Cove: %w", err)
	}
	return cmd.Process.Release()
}

func storeInstallResult(path string, status updateStatus) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".update-result-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := errors.Join(json.NewEncoder(f).Encode(status), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func verifyExecutable(path, expected string, size int64) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != size || size <= 0 {
		return errors.New("artifact must be a regular file of the expected size")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, size+1))
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(hash.Sum(nil)) != expected {
		return errors.New("artifact size or SHA-256 mismatch")
	}
	return nil
}

func applyInstall(job installJob) error {
	info, err := os.Lstat(job.Target)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
		return errors.New("update requires a regular executable without setuid/setgid")
	}
	if err := checkInstallOwner(info); err != nil {
		return err
	}
	if err := verifyExecutable(job.Stage, job.SHA256, job.ArtifactSize); err != nil {
		return err
	}
	if err := os.Chmod(job.Stage, info.Mode().Perm()); err != nil {
		return err
	}
	recovery := updateFile(job.Target, "recovery")
	if _, err := os.Lstat(recovery); !errors.Is(err, os.ErrNotExist) {
		return errors.New("an unfinished installation requires recovery")
	}
	backup, err := copyExecutable(job.Target, filepath.Dir(job.Target), info.Mode())
	if err != nil {
		return err
	}
	defer os.Remove(backup)
	if err := os.Rename(backup, recovery); err != nil {
		return err
	}
	if err := syncInstallDirectory(filepath.Dir(job.Target)); err != nil {
		return errors.Join(err, os.Remove(recovery))
	}
	if err := replaceExecutable(job.Stage, job.Target); err != nil {
		return errors.Join(err, os.Remove(recovery))
	}
	if err := os.Rename(recovery, updateFile(job.Target, "previous")); err != nil {
		if restoreErr := replaceExecutable(recovery, job.Target); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore executable from %s: %w", recovery, restoreErr))
		}
		return fmt.Errorf("restored executable after backup promotion failed: %w", err)
	}
	if err := syncInstallDirectory(filepath.Dir(job.Target)); err != nil {
		slog.Warn("sync executable directory after replacement", "error", err)
	}
	return nil
}

func replaceExecutable(source, target string) error {
	deadline := time.Now().Add(8 * time.Second)
	for {
		err := os.Rename(source, target)
		if err == nil || runtime.GOOS != "windows" || time.Now().After(deadline) {
			return err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func rollbackExecutable() error {
	target, err := executablePath()
	if err != nil {
		return err
	}
	stage, err := copyExecutable(updateFile(target, "previous"), filepath.Dir(target), 0600)
	if err != nil {
		return err
	}
	f, err := os.Open(stage)
	if err != nil {
		os.Remove(stage)
		return err
	}
	hash := sha256.New()
	size, copyErr := io.Copy(hash, f)
	if err := errors.Join(copyErr, f.Close()); err != nil {
		os.Remove(stage)
		return err
	}
	pipe, err := startInstall(installJob{Stage: stage, Target: target, ArtifactSize: size, SHA256: hex.EncodeToString(hash.Sum(nil))})
	if err != nil {
		os.Remove(stage)
		return err
	}
	_, err = pipe.WriteString("1")
	if err != nil {
		pipe.Close()
	}
	runtime.KeepAlive(pipe)
	return err
}
