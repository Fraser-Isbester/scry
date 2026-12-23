// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

// Command scry-demo boots a realistic multi-cluster simulated fleet (including
// NVIDIA H100 and A100 GPU clusters with Prometheus GPU exporters) using
// internal/fakecluster and execs the real scry binary against it.
package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/fakecluster"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type demoTB struct {
	testing.TB
	tmpDir string
}

func (d *demoTB) Helper()                           {}
func (d *demoTB) Cleanup(func())                    {}
func (d *demoTB) TempDir() string                   { return d.tmpDir }
func (d *demoTB) Fatalf(format string, args ...any) { log.Fatalf(format, args...) }
func (d *demoTB) Errorf(format string, args ...any) { log.Printf("ERROR: "+format, args...) }
func (d *demoTB) Logf(format string, args ...any)   { _ = format; _ = args }

func readyNode(name string, gpus int) *unstructured.Unstructured {
	n := fakecluster.GPUNode(name, gpus)
	st, _ := n.Object["status"].(map[string]any)
	if st == nil {
		st = map[string]any{}
		n.Object["status"] = st
	}
	st["conditions"] = []any{
		map[string]any{"type": "Ready", "status": "True"},
	}
	return n
}

func readyPod(ns, name, node, ip string, gpus int, started time.Time, crashLoop bool) *unstructured.Unstructured {
	p := fakecluster.GPUPod(ns, name, node, gpus, started)
	st, _ := p.Object["status"].(map[string]any)
	if st == nil {
		st = map[string]any{}
		p.Object["status"] = st
	}
	st["podIP"] = ip
	if crashLoop {
		st["phase"] = "Running"
		st["containerStatuses"] = []any{
			map[string]any{
				"name":         "app",
				"ready":        false,
				"restartCount": int64(14),
				"state": map[string]any{
					"waiting": map[string]any{"reason": "CrashLoopBackOff"},
				},
			},
		}
	} else {
		st["phase"] = "Running"
		st["containerStatuses"] = []any{
			map[string]any{
				"name":         "app",
				"ready":        true,
				"restartCount": int64(0),
				"state": map[string]any{
					"running": map[string]any{"startedAt": started.UTC().Format(time.RFC3339)},
				},
			},
		}
	}
	return p
}

func main() {
	tmpDir, err := os.MkdirTemp("", "scry-demo-*")
	if err != nil {
		log.Fatalf("mktemp: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	tb := &demoTB{tmpDir: tmpDir}
	now := time.Now()

	// Cluster 1: prod-use1 (payments)
	c1 := fakecluster.New(tb, fakecluster.Options{Name: "prod-use1"})
	c1.Add(
		readyNode("use1-wk-01", 0),
		readyNode("use1-wk-02", 0),
		readyPod("payments", "ledger-api-7d9c6b4f8-2k9lm", "use1-wk-01", "10.244.1.14", 0, now.Add(-96*time.Hour), false),
		readyPod("payments", "payout-router-5c8d9f4-p3v8k", "use1-wk-02", "10.244.1.22", 0, now.Add(-264*time.Hour), false),
		readyPod("payments", "settlement-worker-6b5f8-m7n2r", "use1-wk-02", "10.244.1.38", 0, now.Add(-22*time.Minute), true),
	)

	// Cluster 2: prod-euw1 (payments)
	c2 := fakecluster.New(tb, fakecluster.Options{Name: "prod-euw1"})
	c2.Add(
		readyNode("euw1-wk-01", 0),
		readyNode("euw1-wk-02", 0),
		readyPod("payments", "ledger-api-7d9c6b4f8-9x4qp", "euw1-wk-01", "10.244.2.11", 0, now.Add(-96*time.Hour), false),
		readyPod("payments", "payout-router-5c8d9f4-k1z9m", "euw1-wk-02", "10.244.2.19", 0, now.Add(-264*time.Hour), false),
	)

	// Cluster 3: gpu-train-us (NVIDIA H100s with active training + idle GPU)
	c3 := fakecluster.New(tb, fakecluster.Options{Name: "gpu-train-us"})
	c3.Add(
		readyNode("h100-node-01", 4),
		readyNode("h100-node-02", 4),
		readyPod("ml-train", "llama-70b-pretrain-0", "h100-node-01", "10.244.3.10", 4, now.Add(-18*time.Hour), false),
		readyPod("ml-train", "eval-notebook-idle-0", "h100-node-02", "10.244.3.21", 2, now.Add(-9*time.Hour), false),
	)
	expTrain := &fakecluster.GPUExporter{
		Readings: func() []fakecluster.GPUReading {
			return []fakecluster.GPUReading{
				{Node: "h100-node-01", UUID: "GPU-h100-0", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: 98, MemUsedMiB: 78200, MemFreeMiB: 3720, Temp: 72, Power: 680, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 99, WindowCount: 40},
				{Node: "h100-node-01", UUID: "GPU-h100-1", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: 97, MemUsedMiB: 77900, MemFreeMiB: 4020, Temp: 71, Power: 672, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 98, WindowCount: 40},
				{Node: "h100-node-01", UUID: "GPU-h100-2", Index: "2", Model: "NVIDIA H100-SXM5-80GB", Util: 96, MemUsedMiB: 77400, MemFreeMiB: 4520, Temp: 70, Power: 668, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 97, WindowCount: 40},
				{Node: "h100-node-01", UUID: "GPU-h100-3", Index: "3", Model: "NVIDIA H100-SXM5-80GB", Util: 97, MemUsedMiB: 77600, MemFreeMiB: 4320, Temp: 71, Power: 675, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 98, WindowCount: 40},
				{Node: "h100-node-02", UUID: "GPU-h100-4", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: 0, MemUsedMiB: 400, MemFreeMiB: 81520, Temp: 36, Power: 72, Namespace: "ml-train", Pod: "eval-notebook-idle-0", WindowMax: 0, WindowCount: 40},
				{Node: "h100-node-02", UUID: "GPU-h100-5", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: 0, MemUsedMiB: 400, MemFreeMiB: 81520, Temp: 35, Power: 71, Namespace: "ml-train", Pod: "eval-notebook-idle-0", WindowMax: 0, WindowCount: 40},
			}
		},
	}
	c3.SetPrometheus("monitoring", "http:prometheus-operated:9090", expTrain.Answer)

	// Cluster 4: gpu-infer-eu (NVIDIA A100s with hot GPU)
	c4 := fakecluster.New(tb, fakecluster.Options{Name: "gpu-infer-eu"})
	c4.Add(
		readyNode("a100-node-01", 2),
		readyPod("ml-infer", "vllm-gateway-6f8b9-x2p1l", "a100-node-01", "10.244.4.12", 2, now.Add(-144*time.Hour), false),
	)
	expInfer := &fakecluster.GPUExporter{
		Readings: func() []fakecluster.GPUReading {
			return []fakecluster.GPUReading{
				{Node: "a100-node-01", UUID: "GPU-a100-0", Index: "0", Model: "NVIDIA A100-SXM4-80GB", Util: 84, MemUsedMiB: 65700, MemFreeMiB: 16220, Temp: 68, Power: 340, Namespace: "ml-infer", Pod: "vllm-gateway-6f8b9-x2p1l", WindowMax: 89, WindowCount: 40},
				{Node: "a100-node-01", UUID: "GPU-a100-1", Index: "1", Model: "NVIDIA A100-SXM4-80GB", Util: 91, MemUsedMiB: 70600, MemFreeMiB: 11320, Temp: 91, Power: 398, Namespace: "ml-infer", Pod: "vllm-gateway-6f8b9-x2p1l", WindowMax: 94, WindowCount: 40},
			}
		},
	}
	c4.SetPrometheus("monitoring", "http:prometheus-operated:9090", expInfer.Answer)

	kc := fakecluster.Kubeconfig(tb, c1, c2, c3, c4)

	cfgDir := filepath.Join(tmpDir, "scry-config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		log.Fatalf("mkdir config: %v", err)
	}
	cfgYAML := `scry:
  ui:
    splashless: true
    animations: false
  fleets:
    demo:
      contexts:
        - prod-use1
        - prod-euw1
        - gpu-train-us
        - gpu-infer-eu
`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfgYAML), 0o600); err != nil {
		log.Fatalf("write config.yaml: %v", err)
	}

	scryBin := os.Getenv("SCRY_BIN")
	if scryBin == "" {
		scryBin = "/usr/local/bin/scry"
	}

	cmd := exec.Command(scryBin, "--kubeconfig", kc, "--fleet", "demo", "-A")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"SCRY_CONFIG_DIR="+cfgDir,
		"XDG_CONFIG_HOME="+tmpDir,
		"XDG_DATA_HOME="+tmpDir,
		"XDG_STATE_HOME="+tmpDir,
		"XDG_CACHE_HOME="+tmpDir,
		"XDG_RUNTIME_DIR="+tmpDir,
	)

	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "scry exited: %v\n", err)
		os.Exit(1)
	}
}
