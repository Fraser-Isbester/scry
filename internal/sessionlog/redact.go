// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package sessionlog

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
)

// RedactedPlaceholder is the replacement marker substituted for scrubbed secrets.
const RedactedPlaceholder = "[REDACTED]"

const redactedPrivateKey = "[REDACTED:PRIVATE_KEY]"

var (
	// PEM private key blocks (complete or truncated at EOF).
	pemPrivateKeyRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|\z)`)

	// Basic-auth credentials in URLs (e.g. https://user:pass@host).
	basicAuthURLRe = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*://[^/\s:@]+:)([^/\s@]+)(@)`)

	// Three-part JSON Web Tokens (header.payload.signature).
	jwtRe = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)

	// Provider API keys: Anthropic/OpenAI (sk-), GitHub (ghp_/gho_/ghu_/ghs_/ghr_/github_pat_),
	// AWS access keys (AKIA/ASIA), and Google/Gemini (AIza).
	providerKeyRe = regexp.MustCompile(`\b(?:sk-(?:ant-[A-Za-z0-9_-]{8,}|proj-[A-Za-z0-9_-]{8,}|svcacct-[A-Za-z0-9_-]{8,}|[A-Za-z0-9_-]{16,})|gh[pousr]_[A-Za-z0-9]{16,}|github_pat_[A-Za-z0-9_]{16,}|(?:AKIA|ASIA)[0-9A-Z]{16}\b|AIza[0-9A-Za-z_-]{20,})`) //nolint:lll // One pattern, kept whole.

	// Bearer tokens in Authorization headers or log lines.
	bearerTokenRe = regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{8,}`)

	// HTTP auth headers (Authorization, x-api-key) in quoted or unquoted forms.
	quotedAuthHeaderRe       = regexp.MustCompile(`(?i)((?:"(?:x-api-key|authorization)"|\b(?:x-api-key|authorization))\s*[:=]\s*")[^"\n]*(")`)
	singleQuotedAuthHeaderRe = regexp.MustCompile(`(?i)((?:'(?:x-api-key|authorization)'|\b(?:x-api-key|authorization))\s*[:=]\s*')[^'\n]*(')`)
	unquotedAuthHeaderRe     = regexp.MustCompile(`(?i)(\bauthorization\s*[:=]\s*(?:(?:Basic|Bearer|Token|Digest|AWS4-HMAC-SHA256)\s+)?)([^\s"',;\]\}]+)`)
	unquotedAPIKeyHeaderRe   = regexp.MustCompile(`(?i)(\bx-api-key\s*[:=]\s*)([^\s"',;\]\}]+)`)

	// Kubeconfig and credential key-value pairs in quoted or unquoted forms.
	quotedCredFieldRe       = regexp.MustCompile(`(?i)((?:"(?:client-key-data|client-key|password|token|id-token|refresh-token|access-token)"|\b(?:client-key-data|client-key|password|token|id-token|refresh-token|access-token))\s*[:=]\s*")[^"\n]+(")`) //nolint:lll // One pattern, kept whole.
	singleQuotedCredFieldRe = regexp.MustCompile(`(?i)((?:'(?:client-key-data|client-key|password|token|id-token|refresh-token|access-token)'|\b(?:client-key-data|client-key|password|token|id-token|refresh-token|access-token))\s*[:=]\s*')[^'\n]+(')`) //nolint:lll // One pattern, kept whole.
	unquotedCredFieldRe     = regexp.MustCompile(`(?i)(\b(?:client-key-data|client-key|password|token|id-token|refresh-token|access-token)\s*[:=]\s*)([^\s"',;\]\}]+)`)
)

// sensitiveJSONKeys are JSON object keys whose string values are always scrubbed
// regardless of value format.
var sensitiveJSONKeys = map[string]struct{}{
	"client-key-data":       {},
	"client-key":            {},
	"password":              {},
	"token":                 {},
	"id-token":              {},
	"refresh-token":         {},
	"access-token":          {},
	"authorization":         {},
	"x-api-key":             {},
	"api-key":               {},
	"api_key":               {},
	"apikey":                {},
	"aws_secret_access_key": {},
}

// RedactSecrets scrubs API keys, bearer/auth headers, PEM private keys, JWTs,
// basic-auth URL credentials, and kubeconfig credential fields from s.
func RedactSecrets(s string) string {
	if s == "" {
		return s
	}

	s = pemPrivateKeyRe.ReplaceAllString(s, redactedPrivateKey)
	s = basicAuthURLRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder+"${3}")
	s = jwtRe.ReplaceAllString(s, RedactedPlaceholder)
	s = providerKeyRe.ReplaceAllString(s, RedactedPlaceholder)
	s = bearerTokenRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder)
	s = quotedAuthHeaderRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder+"${2}")
	s = singleQuotedAuthHeaderRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder+"${2}")
	s = unquotedAuthHeaderRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder)
	s = unquotedAPIKeyHeaderRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder)
	s = quotedCredFieldRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder+"${2}")
	s = singleQuotedCredFieldRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder+"${2}")
	s = unquotedCredFieldRe.ReplaceAllString(s, "${1}"+RedactedPlaceholder)

	return s
}

// RedactJSON recursively scrubs secrets from a JSON payload while preserving
// valid JSON structure.
func RedactJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return json.RawMessage(RedactSecrets(string(raw)))
	}

	scrubbed := redactJSONValue(decoded)
	out, err := json.Marshal(scrubbed)
	if err != nil {
		return json.RawMessage(RedactSecrets(string(raw)))
	}

	return json.RawMessage(out)
}

func redactJSONValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, elem := range val {
			if isSensitiveJSONKey(k) {
				if s, ok := elem.(string); ok && s != "" {
					val[k] = RedactedPlaceholder
					continue
				}
			}
			val[k] = redactJSONValue(elem)
		}
		return val
	case []any:
		for i, elem := range val {
			val[i] = redactJSONValue(elem)
		}
		return val
	case string:
		return RedactSecrets(val)
	default:
		return v
	}
}

func isSensitiveJSONKey(key string) bool {
	_, ok := sensitiveJSONKeys[strings.ToLower(strings.TrimSpace(key))]
	return ok
}
