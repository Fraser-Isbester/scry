// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js && wasm

package main

import (
	"fmt"
	"log/slog"
	"syscall/js"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/client"
	"github.com/fraser-isbester/scry/internal/config"
	"github.com/fraser-isbester/scry/internal/fakecluster"
	"github.com/fraser-isbester/scry/internal/view"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

type wasmTB struct {
	testing.TB
}

func (wasmTB) Helper()                    {}
func (wasmTB) Cleanup(func())             {}
func (wasmTB) TempDir() string            { return "/tmp" }
func (wasmTB) Fatalf(f string, a ...any)  { fmt.Printf("FATAL: "+f+"\n", a...) }
func (wasmTB) Errorf(f string, a ...any)  { fmt.Printf("ERROR: "+f+"\n", a...) }
func (wasmTB) Logf(string, ...any)        {}

func readyNode(name string, gpus int) *unstructured.Unstructured {
	n := fakecluster.GPUNode(name, gpus)
	st, _ := n.Object["status"].(map[string]any)
	if st == nil {
		st = map[string]any{}
		n.Object["status"] = st
	}
	st["conditions"] = []any{map[string]any{"type": "Ready", "status": "True"}}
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
	st["phase"] = "Running"
	if crashLoop {
		st["containerStatuses"] = []any{map[string]any{
			"name":         "app",
			"ready":        false,
			"restartCount": int64(14),
			"state":        map[string]any{"waiting": map[string]any{"reason": "CrashLoopBackOff"}},
		}}
	} else {
		st["containerStatuses"] = []any{map[string]any{
			"name":         "app",
			"ready":        true,
			"restartCount": int64(0),
			"state":        map[string]any{"running": map[string]any{"startedAt": started.UTC().Format(time.RFC3339)}},
		}}
	}
	return p
}

func main() {
	ready := make(chan struct{})
	js.Global().Set("__scryStart", js.FuncOf(func(_ js.Value, args []js.Value) any {
		cols, rows := 120, 32
		if len(args) >= 2 {
			cols = args[0].Int()
			rows = args[1].Int()
		}
		var writeFn js.Value
		if len(args) >= 3 {
			writeFn = args[2]
		}
		go runScry(cols, rows, writeFn)
		return nil
	}))
	<-ready
}

func runScry(cols, rows int, writeFn js.Value) {
	scr := newXtermScreen(cols, rows, writeFn)
	js.Global().Set("__scryInput", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			scr.feedKey(args[0].String())
		}
		return nil
	}))
	js.Global().Set("__scryResize", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			scr.resize(args[0].Int(), args[1].Int())
		}
		return nil
	}))

	tb := wasmTB{}
	now := time.Now()
	c := fakecluster.New(tb, fakecluster.Options{Name: "gpu-train-us"})
	c.Add(
		readyNode("h100-node-01", 4),
		readyNode("h100-node-02", 4),
		readyNode("wk-payments-01", 0),
		readyPod("ml-train", "llama-70b-pretrain-0", "h100-node-01", "10.244.3.10", 4, now.Add(-18*time.Hour), false),
		readyPod("ml-train", "eval-notebook-idle-0", "h100-node-02", "10.244.3.21", 2, now.Add(-9*time.Hour), false),
		readyPod("payments", "ledger-api-7d9c6b4f8-2k9lm", "wk-payments-01", "10.244.1.14", 0, now.Add(-96*time.Hour), false),
		readyPod("payments", "payout-router-5c8d9f4-p3v8k", "wk-payments-01", "10.244.1.22", 0, now.Add(-264*time.Hour), false),
		readyPod("payments", "settlement-worker-6b5f8-m7n2r", "wk-payments-01", "10.244.1.38", 0, now.Add(-22*time.Minute), true),
	)
	exp := &fakecluster.GPUExporter{
		Readings: func() []fakecluster.GPUReading {
			return []fakecluster.GPUReading{
				{Node: "h100-node-01", UUID: "GPU-h100-0", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: 98, MemUsedMiB: 78200, MemFreeMiB: 3720, Temp: 72, Power: 680, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 99, WindowCount: 40},
				{Node: "h100-node-01", UUID: "GPU-h100-1", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: 97, MemUsedMiB: 77900, MemFreeMiB: 4020, Temp: 71, Power: 672, Namespace: "ml-train", Pod: "llama-70b-pretrain-0", WindowMax: 98, WindowCount: 40},
				{Node: "h100-node-02", UUID: "GPU-h100-4", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: 0, MemUsedMiB: 400, MemFreeMiB: 81520, Temp: 36, Power: 72, Namespace: "ml-train", Pod: "eval-notebook-idle-0", WindowMax: 0, WindowCount: 40},
				{Node: "h100-node-02", UUID: "GPU-h100-5", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: 0, MemUsedMiB: 400, MemFreeMiB: 81520, Temp: 35, Power: 71, Namespace: "ml-train", Pod: "eval-notebook-idle-0", WindowMax: 0, WindowCount: 40},
			}
		},
	}
	c.SetPrometheus("monitoring", "http:prometheus-operated:9090", exp.Answer)

	apiURL := c.URL()
	flags := genericclioptions.NewConfigFlags(false)
	flags.APIServer = &apiURL
	kcfg := client.NewConfig(flags)
	kcfg.SetMetricsSpec(&client.MetricsSpec{
		Name:    "prom",
		Kind:    client.PrometheusKind,
		Service: &client.ServiceRef{Namespace: "monitoring", Name: "prometheus-operated", Port: "9090", Scheme: "http"},
	})
	conn, err := client.NewConnection(kcfg, slog.Default())
	if err != nil {
		fmt.Println("scry wasm connection error:", err)
		return
	}

	cfg := config.NewConfig(kcfg)
	cfg.SetConnection(conn)
	cfg.Scry.UI.Splashless = true
	cfg.Scry.UI.Animations = false

	app := view.NewApp(cfg)
	app.SetScreen(scr)
	if err := app.Init("wasm", 0); err != nil {
		fmt.Println("scry wasm init error:", err)
		return
	}
	if err := app.Run(); err != nil {
		fmt.Println("scry wasm run error:", err)
	}
}
