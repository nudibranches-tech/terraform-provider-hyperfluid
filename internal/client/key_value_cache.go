// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

func (c *Client) CreateKeyValueCache(ctx context.Context, orgID, harborID string, body hyperfluid.CreateHfKeyValueCacheCrdRequestBody) (*hyperfluid.HfKeyValueCacheResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.HfKeyValueCaches().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create key-value cache", err)
	}
	return out, nil
}

func (c *Client) GetKeyValueCache(ctx context.Context, orgID, cacheID string) (*hyperfluid.HfKeyValueCacheResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	cache, err := parseUUID("id", cacheID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.HfKeyValueCaches().Retrieve(ctx, org, cache)
	if err != nil {
		return nil, apiErr("get key-value cache", err)
	}
	return out, nil
}

// FindKeyValueCache resolves a cache's id by name within an environment, or
// ErrNotFound. Backs the data source.
func (c *Client) FindKeyValueCache(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.HfKeyValueCaches().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list key-value caches", err)
	}
	m, err := findByName(out, name, func(x *hyperfluid.HfKeyValueCacheResponse) string {
		return x.Name
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}

func (c *Client) PatchKeyValueCache(ctx context.Context, orgID, cacheID string, body hyperfluid.PatchHfKeyValueCacheCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	cache, err := parseUUID("id", cacheID)
	if err != nil {
		return err
	}
	err = c.api.HfKeyValueCaches().UpdateCrd(ctx, org, cache, body)
	return apiErr("patch key-value cache", err)
}

func (c *Client) DeleteKeyValueCache(ctx context.Context, orgID, cacheID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	cache, err := parseUUID("id", cacheID)
	if err != nil {
		return err
	}
	err = c.api.HfKeyValueCaches().DeleteCrd(ctx, org, cache)
	return ignoreNotFound(apiErr("delete key-value cache", err))
}

// GetKeyValueCacheSpec returns the cache's desired spec, the only view that
// carries its resources.
func (c *Client) GetKeyValueCacheSpec(ctx context.Context, orgID, cacheID string) (*hyperfluid.HfKeyValueCacheCrdSpecResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", cacheID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.HfKeyValueCaches().RetrieveCrd(ctx, org, id)
	if err != nil {
		return nil, apiErr("get key-value cache spec", err)
	}
	return out, nil
}
