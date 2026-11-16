// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Sapience AI agent: chat channels and their shared limits ──────────────
//
// Every write answers the whole AiAgentChannelsResponse, so a caller maps its
// state from the write's own answer. A PUT replaces the block it names.

// GetAiAgentChannels reads the chat channels of an agent, their state and the
// channel limits. ErrNotFound means the agent is gone.
func (c *Client) GetAiAgentChannels(ctx context.Context, orgID, agentID string) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().List(ctx, org, id)
	if err != nil {
		return nil, refusedOr("get agent channels", err)
	}
	return out, nil
}

func (c *Client) SetAiAgentMatrixChannel(ctx context.Context, orgID, agentID string, body hyperfluid.AiAgentMatrixChannelConfig) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().Matrix().Update(ctx, org, id, body)
	if err != nil {
		return nil, refusedOr("set the Matrix channel", err)
	}
	return out, nil
}

// ReloginAiAgentMatrixChannel asks the operator for one more Matrix login. The
// console answers 409 (a RefusedError) without a Matrix channel or before the
// bot's first device.
func (c *Client) ReloginAiAgentMatrixChannel(ctx context.Context, orgID, agentID string) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().Matrix().Relogin(ctx, org, id)
	if err != nil {
		return nil, refusedOr("request a Matrix re-login", err)
	}
	return out, nil
}

func (c *Client) SetAiAgentSlackChannel(ctx context.Context, orgID, agentID string, body hyperfluid.AiAgentSlackChannelConfig) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().Slack().Update(ctx, org, id, body)
	if err != nil {
		return nil, refusedOr("set the Slack channel", err)
	}
	return out, nil
}

func (c *Client) SetAiAgentDiscordChannel(ctx context.Context, orgID, agentID string, body hyperfluid.AiAgentDiscordChannelConfig) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().UpdateDiscord(ctx, org, id, body)
	if err != nil {
		return nil, refusedOr("set the Discord channel", err)
	}
	return out, nil
}

func (c *Client) SetAiAgentChannelLimits(ctx context.Context, orgID, agentID string, body hyperfluid.AiAgentChannelLimitsDto) (*hyperfluid.AiAgentChannelsResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().ChannelLimits().Update(ctx, org, id, body)
	if err != nil {
		return nil, refusedOr("set the channel limits", err)
	}
	return out, nil
}

// AgentChannel names one chat channel for RemoveAiAgentChannel.
type AgentChannel string

const (
	ChannelMatrix  AgentChannel = "matrix"
	ChannelSlack   AgentChannel = "slack"
	ChannelDiscord AgentChannel = "discord"
)

// RemoveAiAgentChannel removes a channel: its block and its interface go in one
// write, and the operator tears that part of the gateway down. An agent that is
// gone has nothing to remove, so a 404 is success.
func (c *Client) RemoveAiAgentChannel(ctx context.Context, orgID, agentID string, channel AgentChannel) error {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return err
	}
	channels := c.api.AiAgents().Channels()
	switch channel {
	case ChannelMatrix:
		_, err = channels.Matrix().Delete(ctx, org, id)
	case ChannelSlack:
		_, err = channels.Slack().Delete(ctx, org, id)
	case ChannelDiscord:
		_, err = channels.DeleteDiscord(ctx, org, id)
	default:
		return fmt.Errorf("hyperfluid: unknown agent channel %q", channel)
	}
	return ignoreNotFound(refusedOr("remove the "+string(channel)+" channel", err))
}

// ResetAiAgentChannelLimits removes the agent's limits: the runtime's defaults
// apply again. A 404 (agent gone) is success.
func (c *Client) ResetAiAgentChannelLimits(ctx context.Context, orgID, agentID string) error {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return err
	}
	_, err = c.api.AiAgents().ChannelLimits().Delete(ctx, org, id)
	return ignoreNotFound(refusedOr("reset the channel limits", err))
}

// GetAiAgentSlackManifest returns the Slack app manifest for this agent, to
// create the Slack app its tokens come from.
func (c *Client) GetAiAgentSlackManifest(ctx context.Context, orgID, agentID string) (*hyperfluid.AiAgentSlackManifestResponse, error) {
	org, id, err := agentIDs(orgID, agentID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AiAgents().Channels().Slack().RetrieveManifest(ctx, org, id)
	if err != nil {
		return nil, apiErr("get the Slack app manifest", err)
	}
	return out, nil
}
