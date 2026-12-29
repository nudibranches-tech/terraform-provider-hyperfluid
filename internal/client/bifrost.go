// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Bifrost (data source) ─────────────────────────────────────────────────
//
// Bifrost is the cluster's query layer; its connection endpoints and feature
// configuration are ambient (one per deployment, not org-scoped), so the data
// source reads them without any lookup key.

// GetBifrostInfo returns Bifrost's connection endpoints (REST / pgwire / GraphQL).
func (c *Client) GetBifrostInfo(ctx context.Context) (*hyperfluid.BifrostInfoResponse, error) {
	out, err := c.api.Bifrost().RetrieveInfo(ctx)
	if err != nil {
		return nil, apiErr("get bifrost info", err)
	}
	return out, nil
}

// GetBifrostFeatures returns Bifrost's current feature configuration.
func (c *Client) GetBifrostFeatures(ctx context.Context) (*hyperfluid.BifrostFeatureStatusResponse, error) {
	out, err := c.api.Bifrost().ListFeatures(ctx)
	if err != nil {
		return nil, apiErr("get bifrost features", err)
	}
	return out, nil
}
