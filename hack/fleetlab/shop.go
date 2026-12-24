// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fraser-isbester/scry/internal/fakecluster"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	keyApp      = "app"
	keyReplicas = "replicas"

	shopFleet        = "prod"
	shopNodes        = 5
	shopNodeCPUMilli = 6400     // of 16 cores
	shopNodeMemory   = 33 << 30 // of 64Gi
)

// shopClusters are the clusters of the shop profile. The columns of
// shopWorkloads follow this order.
var shopClusters = []string{"prod-use1", "prod-usw2", "prod-euw1", "prod-apse2"}

// shopWorkload is a deployment that runs in several clusters.
type shopWorkload struct {
	id       string // namespace/name
	days     int
	replicas [4]int // per cluster, 0 when it is not deployed there
	unready  [4]int
	canary   [4]bool // runs the next image
}

var shopWorkloads = []shopWorkload{
	{id: "checkout/cart", days: 41, replicas: [4]int{6, 6, 4, 4}},
	{id: "checkout/checkout-api", days: 90, replicas: [4]int{12, 12, 8, 6}, unready: [4]int{0, 0, 2, 0}},
	{id: "checkout/pricing", days: 90, replicas: [4]int{4, 4, 3, 3}},
	{id: "identity/sessions", days: 61, replicas: [4]int{5, 5, 5, 3}},
	{id: "identity/token-issuer", days: 61, replicas: [4]int{3, 3, 3, 3}},
	{id: "media/thumbnailer", days: 12, replicas: [4]int{8, 0, 8, 0}},
	{id: "media/uploads", days: 33, replicas: [4]int{4, 4, 4, 2}},
	{id: "payments/fraud-scorer", days: 19, replicas: [4]int{6, 6, 6, 0}},
	{id: "payments/ledger", days: 120, replicas: [4]int{3, 0, 3, 0}},
	{id: "payments/payouts", days: 120, replicas: [4]int{3, 3, 3, 2}},
	{id: "search/indexer", days: 8, replicas: [4]int{2, 2, 2, 2}},
	{id: "search/query", days: 8, replicas: [4]int{9, 9, 6, 6}, canary: [4]bool{true, false, false, false}},
	{id: "search/suggest", days: 27, replicas: [4]int{3, 3, 3, 3}},
	{id: "web/assets", days: 5, replicas: [4]int{4, 4, 4, 4}},
	{id: "web/storefront", days: 5, replicas: [4]int{10, 10, 8, 8}},
}

// startShop starts clusters that run the same applications with some
// differences, which is what the grouped and drift views are for.
func startShop(t testing.TB, now time.Time, out io.Writer) (*simSession, error) {
	t.Helper()

	cc := make([]*fakecluster.Cluster, 0, len(shopClusters))
	for i, name := range shopClusters {
		c := fakecluster.New(t, fakecluster.Options{Name: name})
		seedShopCluster(c, i, now)
		cc = append(cc, c)
	}
	kc := fakecluster.Kubeconfig(t, cc...)
	cfgDir, err := makeConfigDir(kc)
	if err != nil {
		return nil, err
	}

	cfg := fmt.Sprintf("scry:\n  fleets:\n    %s:\n      contexts: [%s]\n", shopFleet, strings.Join(shopClusters, ", "))
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(cfg), 0o600); err != nil {
		return nil, fmt.Errorf("unable to write scry config: %w", err)
	}

	fmt.Fprintln(out, "Run scry in another terminal, with an isolated configuration:")
	fmt.Fprintf(out, "\n  SCRY_CONFIG_DIR=%s SCRY_LOGS_DIR=%s \\\n", cfgDir, cfgDir)
	fmt.Fprintf(out, "  scry --kubeconfig %s --fleet %s -A -c deployments\n", kc, shopFleet)
	fmt.Fprintln(out, "\nCtrl-C to stop the clusters.")
	return &simSession{kubeconfig: kc, configDir: cfgDir}, nil
}

func seedShopCluster(c *fakecluster.Cluster, cluster int, now time.Time) {
	c.EnableMetricsServer()
	for i := range shopNodes {
		name := fmt.Sprintf("node-%d", i+1)
		c.Add(shopNode(name, now))
		c.SetNodeMetrics(name, shopNodeCPUMilli, shopNodeMemory)
	}

	namespaces := map[string]bool{"default": true}
	for i := range shopWorkloads {
		ns, _, _ := strings.Cut(shopWorkloads[i].id, "/")
		namespaces[ns] = true
	}
	for ns := range namespaces {
		c.Add(fakecluster.NewObject("v1", "Namespace", "", ns))
	}

	for i := range shopWorkloads {
		if w := &shopWorkloads[i]; w.replicas[cluster] > 0 {
			seedShopWorkload(c, w, cluster, now)
		}
	}
}

func seedShopWorkload(c *fakecluster.Cluster, w *shopWorkload, cluster int, now time.Time) {
	ns, name, _ := strings.Cut(w.id, "/")
	created := metav1.NewTime(now.AddDate(0, 0, -w.days))
	replicas, ready := w.replicas[cluster], w.replicas[cluster]-w.unready[cluster]
	image := "registry.example.com/" + name + ":1.8.2"
	if w.canary[cluster] {
		image = "registry.example.com/" + name + ":1.9.0"
	}

	d := deployment(ns, name, image)
	d.SetCreationTimestamp(created)
	if spec, ok := d.Object["spec"].(map[string]any); ok {
		spec[keyReplicas] = int64(replicas)
	}
	d.Object[fieldStatus] = map[string]any{
		keyReplicas: int64(replicas), "updatedReplicas": int64(replicas),
		"readyReplicas": int64(ready), "availableReplicas": int64(ready),
	}
	c.Add(d)

	for i := range ready {
		p := runningPod(ns, fmt.Sprintf("%s-%d", name, i+1))
		p.SetLabels(map[string]string{keyApp: name})
		p.SetCreationTimestamp(created)
		if spec, ok := p.Object["spec"].(map[string]any); ok {
			spec["nodeName"] = fmt.Sprintf("node-%d", i%shopNodes+1)
		}
		c.Add(p)
	}
}

func shopNode(name string, now time.Time) *unstructured.Unstructured {
	n := fakecluster.NewObject("v1", "Node", "", name)
	n.SetCreationTimestamp(metav1.NewTime(now.AddDate(0, 0, -120)))
	size := map[string]any{"cpu": "16", "memory": "64Gi"}
	n.Object[fieldStatus] = map[string]any{
		"capacity":    size,
		"allocatable": size,
		"conditions":  []any{map[string]any{fieldType: condReady, fieldStatus: condTrue}},
	}
	return n
}
