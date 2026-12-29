// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/types"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// fakeKeys serves one organization's API keys, with a platform cap of 600
// requests per minute on every key.
func fakeKeys(t *testing.T) (*fakeAPI, *aiApiKeyResource) {
	f, pd := newFakeAPI(t)
	platformRpm := int32(600)
	var keys []hyperfluid.APIKeyResponse
	effective := func(k *hyperfluid.APIKeyResponse) {
		k.PlatformMaxLlmRpm = &platformRpm
		k.EffectiveMaxLlmRpm = &platformRpm
		if k.MaxLlmRpm != nil && *k.MaxLlmRpm < platformRpm {
			k.EffectiveMaxLlmRpm = k.MaxLlmRpm
		}
		k.EffectiveMaxLlmTpm = k.MaxLlmTpm
	}
	f.on("POST", `/api-keys`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[hyperfluid.CreateAPIKeyRequest](t, raw)
		k := hyperfluid.APIKeyResponse{
			ID: uuid.New(), Name: req.Name, KeyPrefix: "hf_ab", Scopes: []string{"model:*"}, CreatedAt: time.Now(),
			MaxLlmRpm: req.MaxLlmRpm, MaxLlmTpm: req.MaxLlmTpm,
		}
		effective(&k)
		keys = append(keys, k)
		return 201, hyperfluid.CreateAPIKeyResponse{
			ID: k.ID, Name: k.Name, Key: "hf_ab.secret", KeyPrefix: k.KeyPrefix, Scopes: k.Scopes, CreatedAt: k.CreatedAt,
		}
	})
	f.on("GET", `/api-keys`, func(string, []byte) (int, any) { return 200, keys })
	f.on("PATCH", `/api-keys/[^/]+`, func(path string, raw []byte) (int, any) {
		req := decodeInto[hyperfluid.UpdateAPIKeyRequest](t, raw)
		for i := range keys {
			if path == "/api/v1/organizations/"+f.org.String()+"/api-keys/"+keys[i].ID.String() {
				// A field left out keeps its ceiling, a null one clears it. The typed
				// body reads both as nil.
				var sent map[string]json.RawMessage
				_ = json.Unmarshal(raw, &sent)
				if _, ok := sent["max_llm_rpm"]; ok {
					keys[i].MaxLlmRpm = nullablePtr(req.MaxLlmRpm)
				}
				if _, ok := sent["max_llm_tpm"]; ok {
					keys[i].MaxLlmTpm = nullablePtr(req.MaxLlmTpm)
				}
				effective(&keys[i])
				return 200, keys[i]
			}
		}
		return 404, map[string]string{"message": "API key not found or already revoked"}
	})
	return f, &aiApiKeyResource{p: pd}
}

func apiKeyPlan() aiApiKeyModel {
	return aiApiKeyModel{
		ID: types.StringUnknown(), Name: types.StringValue("ci"), Scopes: types.SetUnknown(types.StringType),
		ExpiresInDays: types.Int64Null(), Key: types.StringUnknown(),
		MaxLlmRpm: types.Int64Null(), MaxLlmTpm: types.Int64Null(),
		KeyPrefix: types.StringUnknown(), CreatedAt: types.StringUnknown(), ExpiresAt: types.StringUnknown(),
		LastUsedAt:        types.StringUnknown(),
		PlatformMaxLlmRpm: types.Int64Unknown(), PlatformMaxLlmTpm: types.Int64Unknown(),
		EffectiveMaxLlmRpm: types.Int64Unknown(), EffectiveMaxLlmTpm: types.Int64Unknown(),
	}
}

// The ceilings reach the create request and come back with the platform's cap
// and what the gateway enforces.
func TestAiApiKeyCreateWithCeilings(t *testing.T) {
	f, r := fakeKeys(t)
	l := newLifecycle[aiApiKeyModel](t, r)
	plan := apiKeyPlan()
	plan.MaxLlmRpm, plan.MaxLlmTpm = types.Int64Value(60), types.Int64Value(100000)

	got, d := l.create(plan)
	mustSucceed(t, d)

	body := f.calls("POST", `/api-keys`)[0].body
	if body["max_llm_rpm"] != float64(60) || body["max_llm_tpm"] != float64(100000) {
		t.Errorf("create body = %v", body)
	}
	if got.MaxLlmRpm.ValueInt64() != 60 || got.MaxLlmTpm.ValueInt64() != 100000 ||
		got.PlatformMaxLlmRpm.ValueInt64() != 600 || got.EffectiveMaxLlmRpm.ValueInt64() != 60 ||
		got.Key.ValueString() != "hf_ab.secret" {
		t.Errorf("state = %+v", got)
	}
}

// A key without ceilings sends none and reports none of its own.
func TestAiApiKeyCreateWithoutCeilings(t *testing.T) {
	f, r := fakeKeys(t)
	l := newLifecycle[aiApiKeyModel](t, r)
	got, d := l.create(apiKeyPlan())
	mustSucceed(t, d)

	body := f.calls("POST", `/api-keys`)[0].body
	for _, k := range []string{"max_llm_rpm", "max_llm_tpm"} {
		if _, ok := body[k]; ok {
			t.Errorf("create body carries %q: %v", k, body)
		}
	}
	if !got.MaxLlmRpm.IsNull() || !got.MaxLlmTpm.IsNull() || got.EffectiveMaxLlmRpm.ValueInt64() != 600 {
		t.Errorf("state = %+v", got)
	}
}

// Changing one ceiling replaces both: the other is re-sent as it is, and a
// removed one is sent absent, which clears it.
func TestAiApiKeyUpdateReplacesCeilings(t *testing.T) {
	f, r := fakeKeys(t)
	l := newLifecycle[aiApiKeyModel](t, r)
	plan := apiKeyPlan()
	plan.MaxLlmRpm, plan.MaxLlmTpm = types.Int64Value(60), types.Int64Value(100000)
	created, d := l.create(plan)
	mustSucceed(t, d)

	next := created
	next.MaxLlmRpm = types.Int64Value(120)
	next.EffectiveMaxLlmRpm = types.Int64Unknown()
	updated, d := l.update(next, created)
	mustSucceed(t, d)
	patch := f.calls("PATCH", `/api-keys/[^/]+`)
	if len(patch) != 1 || patch[0].body["max_llm_rpm"] != float64(120) || patch[0].body["max_llm_tpm"] != float64(100000) {
		t.Fatalf("PATCH = %v, want both ceilings", patch)
	}
	if updated.MaxLlmRpm.ValueInt64() != 120 || updated.EffectiveMaxLlmRpm.ValueInt64() != 120 {
		t.Errorf("state = %+v", updated)
	}

	next = updated
	next.MaxLlmTpm = types.Int64Null()
	cleared, d := l.update(next, updated)
	mustSucceed(t, d)
	patch = f.calls("PATCH", `/api-keys/[^/]+`)
	if v, sent := patch[1].body["max_llm_tpm"]; !sent || v != nil || patch[1].body["max_llm_rpm"] != float64(120) {
		t.Errorf("PATCH = %v, want an explicit null max_llm_tpm, which clears it", patch[1].body)
	}
	if !cleared.MaxLlmTpm.IsNull() {
		t.Errorf("max_llm_tpm = %v, want cleared", cleared.MaxLlmTpm)
	}

	// Nothing about the ceilings changed: no PATCH.
	_, d = l.update(cleared, cleared)
	mustSucceed(t, d)
	if n := len(f.calls("PATCH", `/api-keys/[^/]+`)); n != 2 {
		t.Errorf("rate limit PATCHes = %d, want 2", n)
	}
}

// A ceiling set in the console shows up on refresh, so Terraform plans it away
// when the configuration does not set it.
func TestAiApiKeyReadReportsCeilings(t *testing.T) {
	_, r := fakeKeys(t)
	l := newLifecycle[aiApiKeyModel](t, r)
	created, d := l.create(apiKeyPlan())
	mustSucceed(t, d)
	if _, err := r.p.API.SetApiKeyRateLimits(t.Context(), r.p.OrgID, created.ID.ValueString(),
		ptr(int32(30)), nil); err != nil {
		t.Fatal(err)
	}
	got, removed, d := l.read(created)
	mustSucceed(t, d)
	if removed || got.MaxLlmRpm.ValueInt64() != 30 || got.Key.ValueString() != "hf_ab.secret" {
		t.Errorf("state = %+v (removed %v)", got, removed)
	}
}
