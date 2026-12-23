// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package main

type demoPod struct {
	Cluster   string
	Namespace string
	Name      string
	Ready     string
	Status    string
	Restarts  string
	CPU       string
	Mem       string
	Node      string
	Age       string
	Fault     bool
}

type demoDeploy struct {
	Cluster   string
	Namespace string
	Name      string
	Ready     string
	UpToDate  string
	Available string
	Image     string
	Age       string
	Fault     bool
}

type demoNode struct {
	Cluster string
	Name    string
	Status  string
	Role    string
	GPUs    string
	CPU     string
	Mem     string
	Version string
	Age     string
	Fault   bool
}

type demoGPU struct {
	Cluster   string
	Node      string
	Index     string
	Model     string
	Util      string
	MemUsed   string
	Temp      string
	Power     string
	Namespace string
	Pod       string
	Diagnosis string
	Fault     bool
}

type demoCluster struct {
	Name    string
	Region  string
	Mode    string
	Status  string
	Nodes   string
	GPUs    string
	Version string
	Fault   bool
}

var demoClusters = []demoCluster{
	{Name: "prod-use1", Region: "us-east-1", Mode: "RW", Status: "reachable", Nodes: "48/48", GPUs: "0", Version: "v1.32.2"},
	{Name: "prod-euw1", Region: "eu-west-1", Mode: "RW", Status: "reachable", Nodes: "42/42", GPUs: "0", Version: "v1.32.2"},
	{Name: "gpu-train-us", Region: "us-central1", Mode: "RW", Status: "reachable", Nodes: "16/16", GPUs: "128x H100", Version: "v1.32.2"},
	{Name: "gpu-infer-eu", Region: "europe-west4", Mode: "RO", Status: "reachable", Nodes: "8/8", GPUs: "32x A100", Version: "v1.32.1"},
	{Name: "edge-apse2", Region: "ap-southeast-2", Mode: "RO", Status: "offline (dial timeout)", Nodes: "0/6", GPUs: "0", Version: "—", Fault: true},
}

var demoPods = []demoPod{
	{Cluster: "prod-use1", Namespace: "payments", Name: "ledger-api-7d9c6b4f8-2k9lm", Ready: "2/2", Status: "Running", Restarts: "0", CPU: "142m", Mem: "312Mi", Node: "use1-wk-04", Age: "4d"},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "ledger-api-7d9c6b4f8-9x4qp", Ready: "2/2", Status: "Running", Restarts: "0", CPU: "128m", Mem: "298Mi", Node: "euw1-wk-11", Age: "4d"},
	{Cluster: "prod-use1", Namespace: "payments", Name: "settlement-worker-6b5f8-m7n2r", Ready: "1/2", Status: "CrashLoopBackOff", Restarts: "14", CPU: "12m", Mem: "94Mi", Node: "use1-wk-09", Age: "22m", Fault: true},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "settlement-worker-6b5f8-v4t8k", Ready: "2/2", Status: "Running", Restarts: "0", CPU: "88m", Mem: "210Mi", Node: "euw1-wk-03", Age: "3d"},
	{Cluster: "prod-use1", Namespace: "payments", Name: "payout-router-5c8d9f4-p3v8k", Ready: "2/2", Status: "Running", Restarts: "0", CPU: "64m", Mem: "180Mi", Node: "use1-wk-02", Age: "11d"},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "payout-router-5c8d9f4-k1z9m", Ready: "2/2", Status: "Running", Restarts: "0", CPU: "71m", Mem: "184Mi", Node: "euw1-wk-07", Age: "11d"},
	{Cluster: "gpu-train-us", Namespace: "ml-train", Name: "llama-70b-pretrain-0", Ready: "1/1", Status: "Running", Restarts: "0", CPU: "14200m", Mem: "184Gi", Node: "h100-node-01", Age: "18h"},
	{Cluster: "gpu-train-us", Namespace: "ml-train", Name: "llama-70b-pretrain-1", Ready: "1/1", Status: "Running", Restarts: "0", CPU: "13950m", Mem: "182Gi", Node: "h100-node-02", Age: "18h"},
	{Cluster: "gpu-train-us", Namespace: "ml-train", Name: "eval-notebook-idle-0", Ready: "1/1", Status: "Running", Restarts: "0", CPU: "40m", Mem: "2Gi", Node: "h100-node-03", Age: "9h", Fault: true},
	{Cluster: "gpu-infer-eu", Namespace: "ml-infer", Name: "vllm-gateway-6f8b9-x2p1l", Ready: "1/1", Status: "Running", Restarts: "0", CPU: "3200m", Mem: "64Gi", Node: "a100-node-01", Age: "6d"},
	{Cluster: "gpu-infer-eu", Namespace: "ml-infer", Name: "vllm-gateway-6f8b9-q9r4n", Ready: "1/1", Status: "Running", Restarts: "0", CPU: "3410m", Mem: "66Gi", Node: "a100-node-02", Age: "6d"},
	{Cluster: "gpu-infer-eu", Namespace: "ml-infer", Name: "embed-worker-5d4c2-j8m3v", Ready: "0/1", Status: "OOMKilled", Restarts: "6", CPU: "0m", Mem: "0Mi", Node: "a100-node-02", Age: "14m", Fault: true},
}

var demoDeployments = []demoDeploy{
	{Cluster: "prod-use1", Namespace: "payments", Name: "ledger-api", Ready: "2/2", UpToDate: "2", Available: "2", Image: "ghcr.io/acme/ledger-api:v2.14.1", Age: "4d"},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "ledger-api", Ready: "2/2", UpToDate: "2", Available: "2", Image: "ghcr.io/acme/ledger-api:v2.14.1", Age: "4d"},
	{Cluster: "prod-use1", Namespace: "payments", Name: "settlement-worker", Ready: "1/2", UpToDate: "2", Available: "1", Image: "ghcr.io/acme/settlement:v1.9.3-rc1", Age: "22m", Fault: true},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "settlement-worker", Ready: "2/2", UpToDate: "2", Available: "2", Image: "ghcr.io/acme/settlement:v1.9.2", Age: "3d"},
	{Cluster: "prod-use1", Namespace: "payments", Name: "payout-router", Ready: "2/2", UpToDate: "2", Available: "2", Image: "ghcr.io/acme/payout:v4.1.0", Age: "11d"},
	{Cluster: "prod-euw1", Namespace: "payments", Name: "payout-router", Ready: "2/2", UpToDate: "2", Available: "2", Image: "ghcr.io/acme/payout:v4.1.0", Age: "11d"},
	{Cluster: "gpu-infer-eu", Namespace: "ml-infer", Name: "vllm-gateway", Ready: "2/2", UpToDate: "2", Available: "2", Image: "vllm/vllm-openai:v0.7.3", Age: "6d"},
	{Cluster: "gpu-infer-eu", Namespace: "ml-infer", Name: "embed-worker", Ready: "0/1", UpToDate: "1", Available: "0", Image: "ghcr.io/acme/embed:v0.4.2", Age: "14m", Fault: true},
}

var demoNodes = []demoNode{
	{Cluster: "prod-use1", Name: "use1-wk-02", Status: "Ready", Role: "worker", GPUs: "0", CPU: "38%", Mem: "61%", Version: "v1.32.2", Age: "42d"},
	{Cluster: "prod-use1", Name: "use1-wk-04", Status: "Ready", Role: "worker", GPUs: "0", CPU: "44%", Mem: "67%", Version: "v1.32.2", Age: "42d"},
	{Cluster: "prod-use1", Name: "use1-wk-09", Status: "Ready", Role: "worker", GPUs: "0", CPU: "29%", Mem: "52%", Version: "v1.32.2", Age: "19d"},
	{Cluster: "prod-euw1", Name: "euw1-wk-03", Status: "Ready", Role: "worker", GPUs: "0", CPU: "41%", Mem: "59%", Version: "v1.32.2", Age: "38d"},
	{Cluster: "prod-euw1", Name: "euw1-wk-11", Status: "Ready", Role: "worker", GPUs: "0", CPU: "35%", Mem: "55%", Version: "v1.32.2", Age: "38d"},
	{Cluster: "gpu-train-us", Name: "h100-node-01", Status: "Ready", Role: "gpu-h100", GPUs: "8/8 H100", CPU: "74%", Mem: "82%", Version: "v1.32.2", Age: "14d"},
	{Cluster: "gpu-train-us", Name: "h100-node-02", Status: "Ready", Role: "gpu-h100", GPUs: "8/8 H100", CPU: "71%", Mem: "80%", Version: "v1.32.2", Age: "14d"},
	{Cluster: "gpu-train-us", Name: "h100-node-03", Status: "Ready", Role: "gpu-h100", GPUs: "4/8 H100", CPU: "8%", Mem: "12%", Version: "v1.32.2", Age: "14d"},
	{Cluster: "gpu-infer-eu", Name: "a100-node-01", Status: "Ready", Role: "gpu-a100", GPUs: "4/4 A100", CPU: "58%", Mem: "73%", Version: "v1.32.1", Age: "27d"},
	{Cluster: "gpu-infer-eu", Name: "a100-node-02", Status: "Ready", Role: "gpu-a100", GPUs: "4/4 A100", CPU: "62%", Mem: "79%", Version: "v1.32.1", Age: "27d"},
}

var demoGPUs = []demoGPU{
	{Cluster: "gpu-train-us", Node: "h100-node-01", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: "98%", MemUsed: "76.4/80Gi", Temp: "72C", Power: "680W", Namespace: "ml-train", Pod: "llama-70b-pretrain-0", Diagnosis: "active"},
	{Cluster: "gpu-train-us", Node: "h100-node-01", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: "97%", MemUsed: "76.1/80Gi", Temp: "71C", Power: "674W", Namespace: "ml-train", Pod: "llama-70b-pretrain-0", Diagnosis: "active"},
	{Cluster: "gpu-train-us", Node: "h100-node-02", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: "96%", MemUsed: "75.8/80Gi", Temp: "70C", Power: "665W", Namespace: "ml-train", Pod: "llama-70b-pretrain-1", Diagnosis: "active"},
	{Cluster: "gpu-train-us", Node: "h100-node-03", Index: "0", Model: "NVIDIA H100-SXM5-80GB", Util: "0%", MemUsed: "0.4/80Gi", Temp: "36C", Power: "72W", Namespace: "ml-train", Pod: "eval-notebook-idle-0", Diagnosis: "IDLE (9h @ 0%)", Fault: true},
	{Cluster: "gpu-train-us", Node: "h100-node-03", Index: "1", Model: "NVIDIA H100-SXM5-80GB", Util: "0%", MemUsed: "0.4/80Gi", Temp: "35C", Power: "71W", Namespace: "ml-train", Pod: "eval-notebook-idle-0", Diagnosis: "IDLE (9h @ 0%)", Fault: true},
	{Cluster: "gpu-infer-eu", Node: "a100-node-01", Index: "0", Model: "NVIDIA A100-SXM4-80GB", Util: "84%", MemUsed: "64.2/80Gi", Temp: "68C", Power: "340W", Namespace: "ml-infer", Pod: "vllm-gateway-6f8b9-x2p1l", Diagnosis: "active"},
	{Cluster: "gpu-infer-eu", Node: "a100-node-02", Index: "0", Model: "NVIDIA A100-SXM4-80GB", Util: "91%", MemUsed: "69.0/80Gi", Temp: "91C", Power: "398W", Namespace: "ml-infer", Pod: "vllm-gateway-6f8b9-q9r4n", Diagnosis: "HOT (91C)", Fault: true},
}
