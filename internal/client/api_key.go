// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// API keys are org-scoped LLM-gateway credentials. There is no GET-by-id
// endpoint, so reads list and match on id. The secret `key` is returned only
// once, by Create.

func (c *Client) CreateApiKey(ctx context.Context, orgID string, body hyperfluid.CreateAPIKeyRequest) (*hyperfluid.CreateAPIKeyResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.APIKeys().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create api key", err)
	}
	return out, nil
}

func (c *Client) ListApiKeys(ctx context.Context, orgID string) ([]hyperfluid.APIKeyResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.APIKeys().List(ctx, org)
	if err != nil {
		return nil, apiErr("list api keys", err)
	}
	return out, nil
}

// GetApiKey returns a key's metadata by id, or ErrNotFound (no GET-by-id route,
// so it lists and matches).
func (c *Client) GetApiKey(ctx context.Context, orgID, keyID string) (*hyperfluid.APIKeyResponse, error) {
	keys, err := c.ListApiKeys(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for i := range keys {
		if keys[i].ID.String() == keyID {
			return &keys[i], nil
		}
	}
	return nil, ErrNotFound
}

// FindApiKeyByName resolves a key by name. API key names are not unique
// (no UNIQUE constraint server-side), so this returns ErrNotFound for no match
// and an explicit error for more than one — never an arbitrary first match.
func (c *Client) FindApiKeyByName(ctx context.Context, orgID, name string) (*hyperfluid.APIKeyResponse, error) {
	keys, err := c.ListApiKeys(ctx, orgID)
	if err != nil {
		return nil, err
	}
	var matches []*hyperfluid.APIKeyResponse
	for i := range keys {
		if keys[i].Name == name {
			matches = append(matches, &keys[i])
		}
	}
	switch len(matches) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("hyperfluid: %d API keys named %q — names are not unique; look the key up by id", len(matches), name)
	}
}

func (c *Client) RevokeApiKey(ctx context.Context, orgID, keyID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	key, err := parseUUID("id", keyID)
	if err != nil {
		return err
	}
	err = c.api.APIKeys().Revoke(ctx, org, key)
	return ignoreNotFound(apiErr("revoke api key", err))
}

// SetApiKeyRateLimits replaces a key's organization-set rate ceilings. The
// ceilings are set together: a nil one is cleared.
func (c *Client) SetApiKeyRateLimits(ctx context.Context, orgID, keyID string, maxRpm *int32, maxTpm *int64) (*hyperfluid.APIKeyResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	key, err := parseUUID("id", keyID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.APIKeys().Update(ctx, org, key, hyperfluid.UpdateAPIKeyRequest{
		MaxLlmRpm: valueOrNull(maxRpm),
		MaxLlmTpm: valueOrNull(maxTpm),
	})
	if err != nil {
		return nil, apiErr("set api key rate limits", err)
	}
	return out, nil
}

// valueOrNull sends a nil value as an explicit null, which clears the field.
func valueOrNull[T any](v *T) *hyperfluid.Nullable[T] {
	if v == nil {
		return hyperfluid.ExplicitNull[T]()
	}
	return hyperfluid.NewNullable(*v)
}
