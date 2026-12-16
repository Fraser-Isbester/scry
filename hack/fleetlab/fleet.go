// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package main

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/fraser-isbester/bosun/internal/fakecluster"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	keyName       = "name"
	keyImage      = "image"
	containerName = "main"
)

var defaultClusterNames = []string{
	"alpha", "bravo", "charlie", "delta", "echo", "foxtrot", "golf", "hotel",
}

func clusterNames(n int) []string {
	names := make([]string, n)
	for i := range names {
		if i < len(defaultClusterNames) {
			names[i] = defaultClusterNames[i]
		} else {
			names[i] = fmt.Sprintf("cluster-%d", i+1)
		}
	}
	return names
}

func startFleet(t testing.TB, n, pods int, out io.Writer) (*simSession, error) {
	t.Helper()

	names := clusterNames(n)
	cc := make([]*fakecluster.Cluster, 0, n)
	for _, name := range names {
		c := fakecluster.New(t, fakecluster.Options{Name: name})
		seedFleetCluster(c, name, pods)
		cc = append(cc, c)
	}

	kc := fakecluster.Kubeconfig(t, cc...)
	cfgDir, err := makeConfigDir(kc)
	if err != nil {
		return nil, err
	}

	printFleetBanner(out, kc, cfgDir, names)
	return &simSession{kubeconfig: kc, configDir: cfgDir}, nil
}

func seedFleetCluster(c *fakecluster.Cluster, name string, pods int) {
	for _, ns := range []string{"default", "kube-system", "apps"} {
		c.Add(fakecluster.NewObject("v1", "Namespace", "", ns))
	}
	for i := 1; i <= pods; i++ {
		c.Add(runningPod("default", fmt.Sprintf("web-%s-%d", name, i)))
	}
	for i := 1; i <= 2; i++ {
		c.Add(runningPod("kube-system", fmt.Sprintf("dns-%s-%d", name, i)))
		c.Add(deployment("default", fmt.Sprintf("web-%s-%d", name, i), "nginx:1.27"))
	}
}

func runningPod(ns, name string) *unstructured.Unstructured {
	p := fakecluster.Pod(ns, name)
	p.Object["spec"] = map[string]any{
		"nodeName": "node-1",
		"containers": []any{
			map[string]any{keyName: containerName, keyImage: "busybox:1.36"},
		},
	}
	p.Object["status"] = map[string]any{
		"phase": "Running",
		"podIP": "10.0.0.1",
		"containerStatuses": []any{
			map[string]any{
				keyName: containerName, "ready": true, "restartCount": int64(0), keyImage: "busybox:1.36",
				"state": map[string]any{"running": map[string]any{}},
			},
		},
	}
	return p
}

func deployment(ns, name, image string) *unstructured.Unstructured {
	d := fakecluster.NewObject("apps/v1", "Deployment", ns, name)
	d.Object["spec"] = map[string]any{
		"replicas": int64(1),
		"selector": map[string]any{"matchLabels": map[string]any{"app": name}},
		"template": map[string]any{
			"metadata": map[string]any{"labels": map[string]any{"app": name}},
			"spec": map[string]any{
				"containers": []any{map[string]any{keyName: containerName, keyImage: image}},
			},
		},
	}
	d.Object["status"] = map[string]any{
		"replicas": int64(1), "readyReplicas": int64(1), "availableReplicas": int64(1),
	}
	return d
}

func printFleetBanner(out io.Writer, kubeconfig, configDir string, names []string) {
	fmt.Fprintf(out, "kubeconfig: %s\n\n", kubeconfig)
	fmt.Fprintln(out, "Run bosun in another terminal, with an isolated configuration:")
	fmt.Fprintf(out, "\n  BOSUN_CONFIG_DIR=%s BOSUN_LOGS_DIR=%s \\\n", configDir, configDir)
	fmt.Fprintf(out, "  bosun --kubeconfig %s --contexts %s\n\n", kubeconfig, strings.Join(names, ","))
	fmt.Fprintf(out, "Single cluster:\n\n  BOSUN_CONFIG_DIR=%s BOSUN_LOGS_DIR=%s \\\n", configDir, configDir)
	fmt.Fprintf(out, "  bosun --kubeconfig %s --context %s\n", kubeconfig, names[0])
	fmt.Fprintln(out, "\nCtrl-C to stop the clusters.")
}
