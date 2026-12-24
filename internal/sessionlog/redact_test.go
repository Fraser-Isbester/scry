// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

package sessionlog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactSecrets(t *testing.T) {
	cases := map[string]struct {
		in         string
		mustNotHas []string
		mustHave   []string
	}{
		"anthropic key": {
			in:         "ANTHROPIC_API_KEY=sk-ant-api03-secretvalue1234567890abcdef",
			mustNotHas: []string{"sk-ant-api03-secretvalue1234567890abcdef"},
			mustHave:   []string{RedactedPlaceholder},
		},
		"openai key": {
			in:         "using key sk-proj-abcdef1234567890xyz and sk-1234567890abcdef1234",
			mustNotHas: []string{"sk-proj-abcdef1234567890xyz", "sk-1234567890abcdef1234"},
			mustHave:   []string{RedactedPlaceholder},
		},
		"github tokens": {
			in:         "ghp_1234567890abcdef1234567890 and github_pat_11ABCDEF1234567890_xyz",
			mustNotHas: []string{"ghp_1234567890abcdef1234567890", "github_pat_11ABCDEF1234567890_xyz"},
			mustHave:   []string{RedactedPlaceholder},
		},
		"aws access key": { //nolint:gosec // An example, to be redacted.
			in:         "AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE",
			mustNotHas: []string{"AKIAIOSFODNN7EXAMPLE"},
			mustHave:   []string{RedactedPlaceholder},
		},
		"gemini api key": { //nolint:gosec // An example, to be redacted.
			in:         "GEMINI_API_KEY=AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe",
			mustNotHas: []string{"AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe"},
			mustHave:   []string{RedactedPlaceholder},
		},
		"bearer token": {
			in:         "Authorization: Bearer super_secret_token_987654321",
			mustNotHas: []string{"super_secret_token_987654321"},
			mustHave:   []string{"Bearer", RedactedPlaceholder},
		},
		"x-api-key header": {
			in:         "x-api-key: my-very-secret-key-value\n",
			mustNotHas: []string{"my-very-secret-key-value"},
			mustHave:   []string{"x-api-key:", RedactedPlaceholder},
		},
		"authorization basic header": {
			in:         "authorization: Basic dXNlcjpzZWNyZXQ=",
			mustNotHas: []string{"dXNlcjpzZWNyZXQ="},
			mustHave:   []string{"Basic", RedactedPlaceholder},
		},
		"pem private key complete": {
			in:         "before\n-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEAsecretdata\n-----END RSA PRIVATE KEY-----\nafter",
			mustNotHas: []string{"MIIEpAIBAAKCAQEAsecretdata", "BEGIN RSA PRIVATE KEY"},
			mustHave:   []string{"before", redactedPrivateKey, "after"},
		},
		"pem private key truncated": {
			in:         "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0",
			mustNotHas: []string{"MIIEvQIBADANBgkqhkiG9w0"},
			mustHave:   []string{redactedPrivateKey},
		},
		"jwt token": {
			in:         "jwt=eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkFsaWNlIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c",
			mustNotHas: []string{"eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9", "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"},
			mustHave:   []string{"jwt=" + RedactedPlaceholder},
		},
		"basic auth url": {
			in:         "connect to https://admin:s3cr3tPass!@api.prod.example.com:6443/v1",
			mustNotHas: []string{"s3cr3tPass!"},
			mustHave:   []string{"https://admin:" + RedactedPlaceholder + "@api.prod.example.com:6443/v1"},
		},
		"kubeconfig credential fields": {
			in:         "users:\n- user:\n    client-key-data: LS0tLS1CRUdJTiBSU0EgUFJJVkFURSBLRVk=\n    password: db-password-123\n    token: kube-sa-token-abcdef123456\n",
			mustNotHas: []string{"LS0tLS1CRUdJTiBSU0EgUFJJVkFURSBLRVk=", "db-password-123", "kube-sa-token-abcdef123456"},
			mustHave:   []string{"client-key-data: " + RedactedPlaceholder, "password: " + RedactedPlaceholder, "token: " + RedactedPlaceholder},
		},
		"safe text untouched": {
			in:         "pod payments/checkout-7f9b restarted 3 times in cluster prod-us-east",
			mustNotHas: []string{RedactedPlaceholder},
			mustHave:   []string{"pod payments/checkout-7f9b restarted 3 times in cluster prod-us-east"},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := RedactSecrets(tc.in)
			for _, forbidden := range tc.mustNotHas {
				assert.NotContains(t, got, forbidden)
			}
			for _, want := range tc.mustHave {
				assert.Contains(t, got, want)
			}
		})
	}
}

func TestRedactJSONPreservesStructureAndNumbers(t *testing.T) {
	raw := json.RawMessage(`{
		"promptGen": 9007199254740993,
		"text": "check https://user:topsecret@cluster.local with sk-ant-api03-abcdef1234567890",
		"nested": {
			"client-key-data": "QUJDREVG",
			"password": "my-password",
			"token": "my-token",
			"authorization": "Bearer xyz123456789",
			"x-api-key": "raw-api-key",
			"safe": "v1/pods"
		},
		"items": ["AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe", "ok"]
	}`)

	scrubbed := RedactJSON(raw)
	require.True(t, json.Valid(scrubbed))

	s := string(scrubbed)
	for _, secret := range []string{
		"topsecret",
		"sk-ant-api03-abcdef1234567890",
		"QUJDREVG",
		"my-password",
		"my-token",
		"xyz123456789",
		"raw-api-key",
		"AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe",
	} {
		assert.NotContains(t, s, secret)
	}
	assert.Contains(t, s, "9007199254740993")
	assert.Contains(t, s, "v1/pods")
	assert.Contains(t, s, `"ok"`)
}

func TestStoreAppendRedactsSecretsBeforeDiskWrite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	store, err := NewStore(dir)
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	secrets := []string{
		"sk-ant-api03-neverwrite1234567890",
		"ghp_1234567890abcdef1234567890",
		"AKIAIOSFODNN7EXAMPLE",
		"AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe",
		"super_secret_bearer_token",
		"urlpass999",
		"QUJDREVGSElKS0xNTg==",
		"MIIEpAIBAAKCAQEAsecretpem",
	}

	_, err = store.Append("s-redact", EventSessionCreated, SessionCreatedPayload{
		Title:         "triage with " + secrets[0],
		Provider:      "anthropic",
		WritesEnabled: true,
	})
	require.NoError(t, err)

	evPrompt, err := store.Append("s-redact", EventUserPrompt, UserPromptPayload{
		Text:    "use https://ops:" + secrets[5] + "@k8s.local and " + secrets[1],
		IsEvent: true,
	})
	require.NoError(t, err)
	var up UserPromptPayload
	require.NoError(t, evPrompt.UnmarshalPayload(&up))
	assert.True(t, up.IsEvent)
	assert.NotContains(t, up.Text, secrets[1])
	assert.NotContains(t, up.Text, secrets[5])

	_, err = store.Append("s-redact", EventToolCall, ToolCallPayload{
		CallID: "c1",
		Name:   "inspect",
		Input:  json.RawMessage(`{"client-key-data":"` + secrets[6] + `","aws":"` + secrets[2] + `"}`),
	})
	require.NoError(t, err)

	_, err = store.Append("s-redact", EventToolResult, ToolResultPayload{
		CallID: "c1",
		Name:   "inspect",
		Output: "Authorization: Bearer " + secrets[4] + "\n-----BEGIN PRIVATE KEY-----\n" + secrets[7] + "\n-----END PRIVATE KEY-----",
	})
	require.NoError(t, err)

	_, err = store.Append("s-redact", EventNotice, NoticePayload{
		Level: "warn",
		Text:  "key=" + secrets[3],
	})
	require.NoError(t, err)

	diskBytes, err := os.ReadFile(filepath.Join(dir, "s-redact.jsonl"))
	require.NoError(t, err)
	diskText := string(diskBytes)
	for _, secret := range secrets {
		assert.NotContains(t, diskText, secret, "secret %q must never be persisted to disk", secret)
	}
	assert.Contains(t, diskText, RedactedPlaceholder)
}

func TestSessionSnapshotNewFieldsAndPendingApprovalClearing(t *testing.T) {
	store, err := NewStore(filepath.Join(t.TempDir(), "sessions"))
	require.NoError(t, err)
	defer func() { require.NoError(t, store.Close()) }()

	_, err = store.Append("s-new", EventSessionCreated, SessionCreatedPayload{
		Title:         "prod triage",
		Mode:          "safety",
		Model:         "claude-sonnet",
		WritesEnabled: true,
		Provider:      "anthropic",
	})
	require.NoError(t, err)

	_, err = store.Append("s-new", EventNotice, NoticePayload{
		Level: "info",
		Text:  "watching pod restarts",
	})
	require.NoError(t, err)

	_, err = store.Append("s-new", EventAutoApproveChanged, AutoApprovePayload{
		Cluster:  "prod-eu",
		Approved: true,
	})
	require.NoError(t, err)
	_, err = store.Append("s-new", EventAutoApproveChanged, AutoApprovePayload{
		Cluster:  "prod-us",
		Approved: true,
	})
	require.NoError(t, err)
	// Duplicate add should be idempotent.
	_, err = store.Append("s-new", EventAutoApproveChanged, AutoApprovePayload{
		Cluster:  "prod-eu",
		Approved: true,
	})
	require.NoError(t, err)

	_, err = store.Append("s-new", EventApprovalRequested, ApprovalRequestedPayload{
		ApprovalID: "appr-1",
		Summary:    "scale deploy/api",
		Verb:       "scale",
		Object:     "prod-us/default/api",
		Reason:     "high cpu",
		Clusters:   []string{"prod-us"},
		CanTrust:   true,
	})
	require.NoError(t, err)

	snap, ok := store.Snapshot("s-new")
	require.True(t, ok)
	assert.True(t, snap.WritesEnabled)
	assert.Equal(t, "anthropic", snap.Provider)
	assert.Equal(t, []string{"prod-eu", "prod-us"}, snap.AutoApproved)
	require.NotNil(t, snap.PendingApproval)
	assert.Equal(t, "scale", snap.PendingApproval.Verb)
	assert.Equal(t, "prod-us/default/api", snap.PendingApproval.Object)
	assert.Equal(t, "high cpu", snap.PendingApproval.Reason)

	// Mutating cloned snapshot must not alias store state.
	snap.AutoApproved[0] = "mutated"
	snap2, ok := store.Snapshot("s-new")
	require.True(t, ok)
	assert.Equal(t, []string{"prod-eu", "prod-us"}, snap2.AutoApproved)

	// StatusIdle clears PendingApproval.
	_, err = store.Append("s-new", EventStatusChanged, StatusChangedPayload{
		Status: StatusIdle,
		Unread: false,
	})
	require.NoError(t, err)
	snap3, ok := store.Snapshot("s-new")
	require.True(t, ok)
	assert.Equal(t, StatusIdle, snap3.Status)
	assert.Nil(t, snap3.PendingApproval)

	// Revoke auto-approve.
	_, err = store.Append("s-new", EventAutoApproveChanged, AutoApprovePayload{
		Cluster:  "prod-eu",
		Approved: false,
	})
	require.NoError(t, err)
	snap4, ok := store.Snapshot("s-new")
	require.True(t, ok)
	assert.Equal(t, []string{"prod-us"}, snap4.AutoApproved)
}
