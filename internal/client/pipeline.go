// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// GetOrganizationSlug returns the organization's slug, which a pipeline
// request carries alongside its id.
func (c *Client) GetOrganizationSlug(ctx context.Context, orgID string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	out, err := c.api.Organizations().Retrieve(ctx, org)
	if err != nil {
		return "", apiErr("get organization", err)
	}
	return out.Slug, nil
}

// CreatePipeline posts a complete request body as it is: the request is an
// eleven-way union the provider passes through, and only the API judges it.
func (c *Client) CreatePipeline(ctx context.Context, body map[string]any) (*hyperfluid.PipelineResponseData, error) {
	// A union decoded from an empty object is sent back empty, so every property
	// on the wire comes from body.
	var empty hyperfluid.CreatePipelineRequestV2
	if err := json.Unmarshal([]byte(`{}`), &empty); err != nil {
		return nil, fmt.Errorf("encode pipeline: %w", err)
	}
	properties := make([]hyperfluid.RequestOption, 0, len(body))
	for name, value := range body {
		// WithJSONSet reads a dot as a path, which would write into another property.
		if strings.Contains(name, ".") {
			return nil, fmt.Errorf("encode pipeline: unknown property %q", name)
		}
		properties = append(properties, hyperfluid.WithJSONSet(name, value))
	}
	out, err := c.api.Pipelines().Create(ctx, empty, properties...)
	if err != nil {
		return nil, apiErr("create pipeline", err)
	}
	return out, nil
}

func (c *Client) GetPipeline(ctx context.Context, orgID, id string) (*hyperfluid.PipelineDetailResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	pipeline, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Pipelines().Retrieve(ctx, org, pipeline)
	if err != nil {
		return nil, apiErr("get pipeline", err)
	}
	return out, nil
}

func (c *Client) UpdatePipeline(ctx context.Context, orgID, id string, body hyperfluid.UpdatePipelineRequest) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	pipeline, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.Pipelines().Update(ctx, org, pipeline, body)
	return apiErr("update pipeline", err)
}

func (c *Client) DeletePipeline(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	pipeline, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.Pipelines().Delete(ctx, org, pipeline)
	return ignoreNotFound(apiErr("delete pipeline", err))
}
