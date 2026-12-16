// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package tools

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const (
	kindSecret    = "Secret"
	kindConfigMap = "ConfigMap"

	lastApplied     = "kubectl.kubernetes.io/last-applied-configuration"
	remoteSecretKey = "istio/multiCluster"                  //nolint:gosec // a label name, not a credential.
	saTokenType     = "kubernetes.io/service-account-token" //nolint:gosec // a secret type, not a credential.
	redactedKubecfg = "<redacted: kubeconfig, %d bytes>"
)

var (
	// credentialLine matches the fields of a kubeconfig that carry credentials, wherever they appear.
	credentialLine = regexp.MustCompile(`(?i)\b((?:client-key-data|client-key|id-token|refresh-token|access-token)"?\s*[:=]\s*)("[^"\n]*"|\S+)`)
	// secretManifest matches the kind of a Secret in a manifest.
	secretManifest = regexp.MustCompile(`\bkind"?\s*:\s*"?Secret\b`)
	bearerLine     = regexp.MustCompile(`(?m)^(\s*"?token"?\s*:\s*)[A-Za-z0-9._~+/=-]{24,}\s*$`)
	privateKey     = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?(?:-----END [A-Z ]*PRIVATE KEY-----|\z)`)
)

// scrubText is the last line of defense over any text sent to the model: it blanks
// what is shaped like a credential, whatever produced it.
func scrubText(s string) string {
	s = privateKey.ReplaceAllString(s, "<redacted: private key>")
	s = credentialLine.ReplaceAllString(s, "${1}<redacted>")

	return bearerLine.ReplaceAllString(s, "${1}<redacted>")
}

// looksLikeKubeconfig tells if a value is a kubeconfig, by its keys.
func looksLikeKubeconfig(s string) bool {
	has := func(key string) bool {
		return strings.Contains(s, key+":") || strings.Contains(s, `"`+key+`"`)
	}

	return has("clusters") && (has("users") || has("contexts")) && (has("server") || has("current-context"))
}

// redactObject blanks, in place, what the model must not see in an object.
// Secrets lose their data unless the registry reveals secrets, which never
// covers the credentials of a cluster: Istio remote secrets, service account
// tokens and anything shaped like a kubeconfig stay hidden.
func (r *Registry) redactObject(o *unstructured.Unstructured, showManaged bool) {
	redactObject(o, showManaged, r.o.RevealSecrets)
}

func redactObject(o *unstructured.Unstructured, showManaged, reveal bool) {
	if !showManaged {
		unstructured.RemoveNestedField(o.Object, "metadata", "managedFields")
	}
	switch o.GetKind() {
	case kindSecret:
		redactSecret(o, reveal)
	case kindConfigMap:
		redactConfigMap(o)
	}
	dropCopiedSecret(o)
	scrubValues(o.Object)
}

// dropCopiedSecret removes any annotation that carries a copied Kubernetes
// Secret manifest (whether JSON with escaped characters, YAML, or multi-doc).
func dropCopiedSecret(o *unstructured.Unstructured) {
	anns := o.GetAnnotations()
	if len(anns) == 0 {
		return
	}
	changed := false
	for k, v := range anns {
		if holdsSecretManifest(v) {
			delete(anns, k)
			changed = true
		}
	}
	if changed {
		o.SetAnnotations(anns)
	}
}

// holdsSecretManifest reports whether s looks like or parses as a JSON/YAML
// document containing a Kubernetes Secret object.
func holdsSecretManifest(s string) bool {
	if secretManifest.MatchString(s) {
		return true
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return false
	}
	// Fast path: skip parsing plain strings that cannot be JSON/YAML mappings.
	if !strings.ContainsAny(trimmed, ":{") {
		return false
	}
	var jv any
	if json.Unmarshal([]byte(trimmed), &jv) == nil && containsSecretKind(jv) {
		return true
	}
	dec := yaml.NewDecoder(strings.NewReader(trimmed))
	for {
		var doc any
		if err := dec.Decode(&doc); err != nil {
			break
		}
		if containsSecretKind(doc) {
			return true
		}
	}

	return false
}

func containsSecretKind(v any) bool {
	switch t := v.(type) {
	case map[string]any:
		if k, ok := t["kind"].(string); ok && strings.EqualFold(strings.TrimSpace(k), kindSecret) {
			return true
		}
		for _, e := range t {
			if containsSecretKind(e) {
				return true
			}
		}
	case []any:
		for _, e := range t {
			if containsSecretKind(e) {
				return true
			}
		}
	}

	return false
}

func redactSecret(o *unstructured.Unstructured, reveal bool) {
	anns := o.GetAnnotations()
	if _, ok := anns[lastApplied]; ok {
		delete(anns, lastApplied)
		o.SetAnnotations(anns)
	}
	typ, _, _ := unstructured.NestedString(o.Object, "type")
	hard := o.GetLabels()[remoteSecretKey] == "true" || typ == saTokenType
	for _, field := range []string{"data", "stringData"} {
		m, found, _ := unstructured.NestedMap(o.Object, field)
		if !found {
			continue
		}
		for k, v := range m {
			s, _ := v.(string)
			raw := s
			if field == "data" {
				if dec, err := base64.StdEncoding.DecodeString(s); err == nil {
					raw = string(dec)
				}
			}
			switch {
			case looksLikeKubeconfig(raw):
				m[k] = fmt.Sprintf(redactedKubecfg, len(raw))
			case hard || !reveal:
				m[k] = fmt.Sprintf("<redacted: %d bytes>", len(raw))
			}
		}
		_ = unstructured.SetNestedMap(o.Object, m, field)
	}
}

func redactConfigMap(o *unstructured.Unstructured) {
	m, found, _ := unstructured.NestedMap(o.Object, "data")
	if !found {
		return
	}
	for k, v := range m {
		if s, ok := v.(string); ok && looksLikeKubeconfig(s) {
			m[k] = fmt.Sprintf(redactedKubecfg, len(s))
		}
	}
	_ = unstructured.SetNestedMap(o.Object, m, "data")
}

// redactCredentialString replaces a kubeconfig, else a private key, held by s.
func redactCredentialString(s string) (string, bool) {
	switch {
	case looksLikeKubeconfig(s):
		return fmt.Sprintf(redactedKubecfg, len(s)), true
	case privateKey.MatchString(s):
		return privateKey.ReplaceAllString(s, "<redacted: private key>"), true
	}

	return s, false
}

// scrubValues blanks kubeconfigs and private keys held by string values anywhere in an object.
func scrubValues(v any) {
	switch t := v.(type) {
	case map[string]any:
		for k, e := range t {
			if s, ok := e.(string); ok {
				if r, ok := redactCredentialString(s); ok {
					t[k] = r
				}
				continue
			}
			scrubValues(e)
		}
	case []any:
		for i, e := range t {
			if s, ok := e.(string); ok && looksLikeKubeconfig(s) {
				t[i] = fmt.Sprintf(redactedKubecfg, len(s))
				continue
			}
			scrubValues(e)
		}
	}
}
