//go:build !windows

/*
 * Copyright (c) 2021-present Fabien Potencier <fabien@symfony.com>
 *
 * This file is part of Symfony CLI project
 *
 * This program is free software: you can redistribute it and/or modify
 * it under the terms of the GNU Affero General Public License as
 * published by the Free Software Foundation, either version 3 of the
 * License, or (at your option) any later version.
 *
 * This program is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
 * GNU Affero General Public License for more details.
 *
 * You should have received a copy of the GNU Affero General Public License
 * along with this program. If not, see <http://www.gnu.org/licenses/>.
 */

package local

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/symfony-cli/symfony-cli/local/pid"
)

func TestRunnerWaitsBeforeRestartingFailingCommand(t *testing.T) {
	homeDir := t.TempDir()
	t.Setenv("HOME", homeDir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(homeDir, ".config"))

	projectDir := filepath.Join(homeDir, "project")
	if err := os.MkdirAll(projectDir, 0755); err != nil {
		t.Fatal(err)
	}

	// the first run exits successfully, the second one fails, then the
	// command parks so that the runner stops spawning new processes
	runsLog := filepath.Join(projectDir, "runs.log")
	script := filepath.Join(projectDir, "cmd.sh")
	scriptContent := `#!/bin/sh
echo run >> ` + runsLog + `
n=$(wc -l < ` + runsLog + `)
if [ "$n" -le 1 ]; then exit 0; fi
if [ "$n" -le 2 ]; then exit 1; fi
sleep 30
`
	if err := os.WriteFile(script, []byte(scriptContent), 0755); err != nil {
		t.Fatal(err)
	}

	pidFile := pid.New(projectDir, []string{"/bin/sh", script})
	runner, err := NewRunner(pidFile, RunnerModeLoopAttached)
	if err != nil {
		t.Fatal(err)
	}
	runner.AlwaysRestartOnExit = true

	go func() { _ = runner.Run() }()

	starts := make([]time.Time, 0, 3)
	deadline := time.Now().Add(30 * time.Second)
	for len(starts) < 3 {
		if time.Now().After(deadline) {
			t.Fatalf("expected the command to run 3 times, got %d runs", len(starts))
		}
		if b, err := os.ReadFile(runsLog); err == nil {
			for n := strings.Count(string(b), "\n"); len(starts) < n; {
				starts = append(starts, time.Now())
			}
		}
		time.Sleep(5 * time.Millisecond)
	}

	if gap := starts[2].Sub(starts[1]); gap < 4500*time.Millisecond {
		t.Errorf("restart after a failure happened after only %s, expected a 5 seconds delay", gap)
	}
}

func TestRunnerSignalProcessGroup(t *testing.T) {
	// never let the signals sent below kill the test binary
	ignored := make(chan os.Signal, 1)
	signal.Notify(ignored, syscall.SIGTERM)
	defer signal.Stop(ignored)

	for name, tt := range map[string]struct {
		signalProcessGroup bool
		restart            bool
	}{
		"shutdown":              {signalProcessGroup: true},
		"restart":               {signalProcessGroup: true, restart: true},
		"shutdown command only": {signalProcessGroup: false},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("HOME", dir)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))

			watched := filepath.Join(dir, "watched")
			if err := os.WriteFile(watched, nil, 0644); err != nil {
				t.Fatal(err)
			}

			// like the PHP built-in web server with workers, when asked to stop
			// this command waits for its child without forwarding the signal
			pids := filepath.Join(dir, "pids")
			script := `trap : TERM; sleep 30 & echo $$ $! >> "$0"; wait $!; wait $!`
			pidFile := pid.New(dir, []string{"/bin/sh", "-c", script, pids})
			pidFile.Watched = []string{watched}
			runner, err := NewRunner(pidFile, RunnerModeLoopAttached)
			if err != nil {
				t.Fatal(err)
			}
			runner.SignalProcessGroup = tt.signalProcessGroup

			done := make(chan error, 1)
			go func() { done <- runner.Run() }()

			// the PID file is written once the runner is about to wait for events
			var parent, child int
			waitFor(t, "the command to start", func() bool {
				b, _ := os.ReadFile(pids)
				_, _ = fmt.Sscan(string(b), &parent, &child)
				_, err := os.Stat(pidFile.PidFile())
				return child > 0 && err == nil
			})
			defer func() { _ = syscall.Kill(-parent, syscall.SIGKILL) }()

			if tt.restart {
				waitFor(t, "the command to restart", func() bool {
					_ = os.WriteFile(watched, []byte("changed"), 0644)
					b, _ := os.ReadFile(pids)
					return strings.Count(string(b), "\n") > 1
				})
			}

			if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}

			if !tt.signalProcessGroup {
				time.Sleep(200 * time.Millisecond)
				if err := syscall.Kill(child, 0); err != nil {
					t.Errorf("expected the child not to be signaled: %s", err)
				}
				return
			}
			waitFor(t, "the command and its child to exit", func() bool {
				return syscall.Kill(-parent, 0) == syscall.ESRCH
			})
		})
	}
}

func waitFor(t *testing.T, what string, condition func() bool) {
	t.Helper()

	for deadline := time.Now().Add(10 * time.Second); !condition(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
