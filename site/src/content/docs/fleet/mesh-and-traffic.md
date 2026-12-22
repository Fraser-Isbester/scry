---
title: Service Mesh & Traffic
description: Discover Istio mesh peers, inspect east-west gateways, detect config drift, and trace live traffic.
---

## Istio peer discovery (`@istio`)

`scry --contexts @istio` inspects Istio remote secrets to read **only** the peer API server URLs and matches them against contexts in your own local kubeconfig. Cluster credentials inside remote secrets are never read, stored, logged, or used.

## Mesh view (`:mesh`)

Type `:mesh` to inspect Istio control planes, east-west gateways, trust domains, and peer reachability across your fleet.

## Configuration drift (`:drift`)

Type `:drift` to compare Kubernetes and Istio configuration (Deployments, VirtualServices, DestinationRules, AuthorizationPolicies, ConfigMaps) across clusters in the active fleet and highlight field-level differences.

## Live traffic flow (`:flow`)

Type `:flow` to inspect service-to-service traffic, request rates, error rates, and latencies across namespaces and clusters when a supported telemetry source (Prometheus / Thanos / VictoriaMetrics) is configured.
