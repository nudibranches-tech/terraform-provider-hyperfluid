// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Model servings are org-scoped and addressed by their CRD resource name (the
// server derives it from display_name on create and returns it in the response).

func (c *Client) CreateModelServing(ctx context.Context, orgID string, body hyperfluid.CreateModelServingRequest) (*hyperfluid.ModelServingResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ModelServing().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create model serving", err)
	}
	return out, nil
}

func (c *Client) GetModelServing(ctx context.Context, orgID, name string) (*hyperfluid.ModelServingResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ModelServing().Retrieve(ctx, org, name)
	if err != nil {
		return nil, apiErr("get model serving", err)
	}
	return out, nil
}

func (c *Client) PatchModelServing(ctx context.Context, orgID, name string, body hyperfluid.PatchModelServingRequest) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	_, err = c.api.ModelServing().Update(ctx, org, name, body)
	return apiErr("patch model serving", err)
}

func (c *Client) DeleteModelServing(ctx context.Context, orgID, name string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	err = c.api.ModelServing().Delete(ctx, org, name)
	return ignoreNotFound(apiErr("delete model serving", err))
}
