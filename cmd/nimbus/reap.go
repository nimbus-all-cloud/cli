package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// workdirPrefix is the ephemeral-workdir naming scheme shared by
// `nimbus test` (creator) and `nimbus reap` (cleaner).
const workdirPrefix = "nimbus-test-"

func runReap(args []string) int {
	fs := flag.NewFlagSet("nimbus reap", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	olderThan := fs.Duration("older-than", time.Hour, "only reap workdirs older than `DUR`")
	dryRun := fs.Bool("dry-run", false, "list reapable workdirs without deleting them")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	return reap(os.TempDir(), *olderThan, *dryRun, os.Stdout, os.Stderr)
}

// reap scans tmpdir for nimbus-test-* workdirs and deletes those that are
// both older than olderThan and owned by a dead pid (or ownerless). It is the
// reaper for state leaked by force-killed `nimbus test` runs.
func reap(tmpdir string, olderThan time.Duration, dryRun bool, stdout, stderr io.Writer) int {
	entries, err := os.ReadDir(tmpdir)
	if err != nil {
		fmt.Fprintf(stderr, "nimbus reap: read %s: %v\n", tmpdir, err)
		return 1
	}
	now := time.Now()
	reaped := 0
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), workdirPrefix) {
			continue
		}
		dir := filepath.Join(tmpdir, e.Name())
		meta, started := workdirState(dir, e)
		age := now.Sub(started)
		if age < olderThan {
			continue
		}
		if pidAlive(meta.PID) {
			fmt.Fprintf(stdout, "skip %s (age %s, pid %d still alive)\n", dir, age.Round(time.Second), meta.PID)
			continue
		}
		if dryRun {
			fmt.Fprintf(stdout, "would remove %s (age %s, pid %d dead)\n", dir, age.Round(time.Second), meta.PID)
		} else {
			if err := os.RemoveAll(dir); err != nil {
				fmt.Fprintf(stderr, "nimbus reap: remove %s: %v\n", dir, err)
				continue
			}
			fmt.Fprintf(stdout, "removed %s (age %s, pid %d dead)\n", dir, age.Round(time.Second), meta.PID)
		}
		reaped++
	}
	verb := "reaped"
	if dryRun {
		verb = "would reap"
	}
	fmt.Fprintf(stdout, "nimbus reap: %s %d workdir(s) in %s\n", verb, reaped, tmpdir)
	return 0
}

// workdirState reads meta.json from dir; if it is missing or malformed it
// falls back to the directory mtime and pid 0 (ownerless → reapable).
func workdirState(dir string, e os.DirEntry) (workDirMeta, time.Time) {
	started := time.Now()
	if info, err := e.Info(); err == nil {
		started = info.ModTime()
	}
	var meta workDirMeta
	data, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return meta, started
	}
	if err := json.Unmarshal(data, &meta); err != nil {
		return workDirMeta{}, started
	}
	if !meta.StartedAt.IsZero() {
		started = meta.StartedAt
	}
	return meta, started
}

// pidAlive reports whether pid refers to a live process.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func init() {
	registerCommand("reap", `nimbus reap [--older-than DUR] [--dry-run]
      Delete stale $TMPDIR/nimbus-test-* workdirs whose owning pid is dead.`,
		runReap)
}
