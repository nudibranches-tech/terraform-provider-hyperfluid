// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Sapience AI agent ──────────────────────────────────────────────────────

func (c *Client) CreateAiAgent(ctx context.Context, orgID string, body hyperfluid.CreateAiAgentRequest) (*hyperfluid.AiAgentResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create agent", err)
	}
	return out, nil
}

func (c *Client) GetAiAgent(ctx context.Context, orgID, agentID string) (*hyperfluid.AiAgentResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Retrieve(ctx, org, id)
	if err != nil {
		return nil, apiErr("get agent", err)
	}
	return out, nil
}

// FindAiAgent resolves an agent by name within an environment, or
// ErrNotFound. Agents are listed organization-wide.
func (c *Client) FindAiAgent(ctx context.Context, orgID, harborID, name string) (*hyperfluid.AiAgentResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().List(ctx, org)
	if err != nil {
		return nil, apiErr("list agents", err)
	}
	return find(out, func(a *hyperfluid.AiAgentResponse) bool {
		return a.HarborID == harbor && a.Name == name
	})
}

func (c *Client) UpdateAiAgent(ctx context.Context, orgID, agentID string, body hyperfluid.UpdateAiAgentRequest) (*hyperfluid.AiAgentResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Update(ctx, org, id, body)
	if err != nil {
		return nil, apiErr("update agent", err)
	}
	return out, nil
}

func (c *Client) DeleteAiAgent(ctx context.Context, orgID, agentID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", agentID)
	if err != nil {
		return err
	}
	err = c.api.AiAgents().Delete(ctx, org, id)
	return ignoreNotFound(apiErr("delete agent", err))
}
