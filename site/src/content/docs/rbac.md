---
title: Cluster permissions
description: The Kubernetes access scry needs, and roles to grant it.
---

scry has no access of its own: it uses yours, and shows what you may see. `:perm` (or `:perms`,
`:permissions`) lists what each cluster of the [fleet](/labs/scry/fleets/) allows you.

## Read access

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: scry-read
rules:
  - apiGroups: [""]
    resources:
      - configmaps
      - endpoints
      - events
      - limitranges
      - namespaces
      - nodes
      - persistentvolumeclaims
      - persistentvolumes
      - pods
      - pods/log
      - replicationcontrollers
      - resourcequotas
      - serviceaccounts
      - services
    verbs: [get, list, watch]
  - apiGroups: [apps, autoscaling, batch, networking.k8s.io, policy]
    resources: ["*"]
    verbs: [get, list, watch]
  - apiGroups: [apiextensions.k8s.io]
    resources: [customresourcedefinitions]
    verbs: [get, list, watch]
  - apiGroups: [rbac.authorization.k8s.io]
    resources: [clusterroles, clusterrolebindings, roles, rolebindings]
    verbs: [get, list, watch]
  - apiGroups: [metrics.k8s.io]
    resources: [nodes, pods]
    verbs: [get, list, watch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: scry-read
subjects:
  - kind: User
    name: alice
    apiGroup: rbac.authorization.k8s.io
roleRef:
  kind: ClusterRole
  name: scry-read
  apiGroup: rbac.authorization.k8s.io
```

Secrets are left out. Add `secrets` to the first rule for people who may read every secret in the
cluster. Do not shorten the rule to `"*"`: that would grant them too, and `nodes/proxy`, which gives
access to the kubelet and so to every pod. Add the API groups of your custom resources.

To keep someone to one namespace, bind the role there with a `RoleBinding`. Nodes and other
cluster-wide resources are then out of reach, and scry shows the rest.

## Debugging

Reading logs is covered above. Shells and ports need:

```yaml
rules:
  - apiGroups: [""]
    resources: [pods/exec, pods/attach, pods/portforward]
    verbs: [create]
```

## Write access

```yaml
rules:
  - apiGroups: [""]
    resources: [pods]
    verbs: [patch, update, delete]
  - apiGroups: [apps]
    resources: [deployments, statefulsets, daemonsets]
    verbs: [patch, update, delete]
  - apiGroups: [apps]
    resources: [deployments/scale, statefulsets/scale]
    verbs: [get, update]
```

## Istio meshes

The [mesh views](/labs/scry/mesh/) read more than the role above grants:

```yaml
rules:
  - apiGroups: [discovery.k8s.io]
    resources: [endpointslices]
    verbs: [get, list, watch]
  - apiGroups: [networking.istio.io]
    resources: [destinationrules, virtualservices]
    verbs: [get, list, watch]
```

`:ctx istio` also lists the secrets labelled `istio/multiCluster=true` in Istio's root namespace.
Grant that with a `Role` in that namespace, not cluster-wide:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: scry-istio-peers
  namespace: istio-system
rules:
  - apiGroups: [""]
    resources: [secrets]
    verbs: [list]
```

scry reads only the API server URL from each of these secrets, to match it to a context of your
kubeconfig. It never uses the credentials in them.

## Prometheus

A [metrics source](/labs/scry/metrics/) given as a `url` needs nothing here. One given as a `service`,
or found with `discover`, goes through the API server, and needs:

```yaml
rules:
  - apiGroups: [""]
    resources: [services/proxy]
    resourceNames: ["prometheus-operated:9090", "http:prometheus-operated:9090"]
    verbs: [get]
```

Name your own service and port in `resourceNames`. scry only reads through it, and uses
`services/proxy` for nothing else. It never uses `pods/proxy`.
