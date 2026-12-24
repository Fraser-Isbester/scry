// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Command fleetlab starts in-process fake Kubernetes clusters with seed data
// and prints how to point scry at them, so fleet and GPU features can be
// exercised locally without real clusters.
//
//	go run ./hack/fleetlab                     # 3 generic clusters with pods & deployments
//	go run ./hack/fleetlab -profile shop       # 4 clusters running the same applications, with drift
//	go run ./hack/fleetlab -profile gpu        # 3 GPU + vLLM clusters with DCGM telemetry
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// simTB adapts testing.TB so internal/fakecluster can be driven from a
// standalone CLI binary without a test runner.
type simTB struct {
	testing.TB

	baseDir  string
	mx       sync.Mutex
	cleanups []func()
}

func (*simTB) Helper()      {}
func (*simTB) Name() string { return "fleetlab" }

func (s *simTB) Cleanup(fn func()) {
	s.mx.Lock()
	defer s.mx.Unlock()
	s.cleanups = append(s.cleanups, fn)
}

func (s *simTB) TempDir() string {
	if s.baseDir != "" {
		d, err := os.MkdirTemp(s.baseDir, "sim-")
		if err != nil {
			s.Fatalf("unable to create temp dir in %s: %v", s.baseDir, err)
		}
		s.Cleanup(func() { _ = os.RemoveAll(d) })
		return d
	}
	d, err := os.MkdirTemp("", "fleetlab-")
	if err != nil {
		s.Fatalf("unable to create temp dir: %v", err)
	}
	s.Cleanup(func() { _ = os.RemoveAll(d) })
	return d
}

func (s *simTB) Fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fleetlab: "+format+"\n", args...)
	s.close()
	os.Exit(1)
}

func (*simTB) Errorf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fleetlab error: "+format+"\n", args...)
}

func (*simTB) Logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fleetlab: "+format+"\n", args...)
}

func (s *simTB) close() {
	s.mx.Lock()
	fns := append([]func(){}, s.cleanups...)
	s.cleanups = nil
	s.mx.Unlock()

	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

type simSession struct {
	kubeconfig string
	configDir  string
}

func main() {
	profile := flag.String("profile", "fleet", "simulator profile: fleet, shop or gpu")
	clusters := flag.Int("clusters", 3, "number of fake clusters (fleet profile)")
	pods := flag.Int("pods", 20, "pods seeded in each cluster (fleet profile)")
	dir := flag.String("dir", "", "optional base directory for kubeconfig and scry config")
	flag.Parse()

	if err := run(*profile, *clusters, *pods, *dir, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "fleetlab: %v\n", err)
		os.Exit(1)
	}
}

func run(profile string, clusters, pods int, baseDir string, out io.Writer) error {
	if baseDir != "" {
		if err := os.MkdirAll(baseDir, 0o750); err != nil {
			return fmt.Errorf("unable to create %s: %w", baseDir, err)
		}
	}

	tb := &simTB{baseDir: baseDir}
	defer tb.close()

	switch profile {
	case "fleet":
		if clusters < 1 || pods < 0 {
			return fmt.Errorf("-clusters must be at least 1 and -pods at least 0")
		}
		if _, err := startFleet(tb, clusters, pods, out); err != nil {
			return err
		}
	case "shop":
		if _, err := startShop(tb, time.Now(), out); err != nil {
			return err
		}
	case "gpu":
		if _, err := startGPU(tb, time.Now(), out); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unknown profile %q (want fleet, shop or gpu)", profile)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	fmt.Fprintln(out, "\nShutting down fleetlab...")
	return nil
}

func makeConfigDir(kubeconfig string) (string, error) {
	dir := filepath.Join(filepath.Dir(kubeconfig), "scry")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("unable to create scry config dir: %w", err)
	}
	return dir, nil
}
