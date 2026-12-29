// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Shared models are platform-level (not org-scoped): the catalog of models the
// org can consume. Read-only — backs the hyperfluid_shared_model data source.

func (c *Client) GetSharedModel(ctx context.Context, name string) (*hyperfluid.SharedModelResponse, error) {
	out, err := c.api.SharedModels().Retrieve(ctx, name)
	if err != nil {
		return nil, apiErr("get shared model", err)
	}
	return out, nil
}
