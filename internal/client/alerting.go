// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Alerting is organization-wide. The API has no GET for a single channel, rule
// or threshold, so each one is read by listing its collection.

// ── Notification channels ─────────────────────────────────────────────────

func (c *Client) ListAlertChannels(ctx context.Context, orgID string) ([]hyperfluid.NotificationChannelDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingSettings().Channels().List(ctx, org)
	if err != nil {
		return nil, apiErr("list alert channels", err)
	}
	return out, nil
}

// GetAlertChannel returns the channel with that id, or ErrNotFound.
func (c *Client) GetAlertChannel(ctx context.Context, orgID, id string) (*hyperfluid.NotificationChannelDto, error) {
	channels, err := c.ListAlertChannels(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return find(channels, func(ch *hyperfluid.NotificationChannelDto) bool { return ch.ID.String() == id })
}

// FindAlertChannelByName returns the channel with that name, or ErrNotFound.
func (c *Client) FindAlertChannelByName(ctx context.Context, orgID, name string) (*hyperfluid.NotificationChannelDto, error) {
	channels, err := c.ListAlertChannels(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return findByName(channels, name, func(ch *hyperfluid.NotificationChannelDto) string { return ch.Name })
}

func (c *Client) CreateAlertChannel(ctx context.Context, orgID string, body hyperfluid.ChannelBody) (*hyperfluid.NotificationChannelDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingSettings().Channels().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create alert channel", err)
	}
	return out, nil
}

// UpdateAlertChannel replaces the channel. A body without `url` keeps the
// stored webhook URL.
func (c *Client) UpdateAlertChannel(ctx context.Context, orgID, id string, body hyperfluid.ChannelBody) (*hyperfluid.NotificationChannelDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	cid, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingSettings().Channels().Update(ctx, org, cid, body)
	if err != nil {
		return nil, apiErr("update alert channel", err)
	}
	return out, nil
}

func (c *Client) DeleteAlertChannel(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	cid, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.AlertingSettings().Channels().Delete(ctx, org, cid)
	return ignoreNotFound(apiErr("delete alert channel", err))
}

// ── Matrix bots ───────────────────────────────────────────────────────────

func (c *Client) ListAlertMatrixBots(ctx context.Context, orgID string) ([]hyperfluid.MatrixBotDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingMatrixBots().ListOrganizationAlertingMatrixBots(ctx, org)
	if err != nil {
		return nil, apiErr("list alert matrix bots", err)
	}
	return out, nil
}

// GetAlertMatrixBot returns the bot with that id, or ErrNotFound.
func (c *Client) GetAlertMatrixBot(ctx context.Context, orgID, id string) (*hyperfluid.MatrixBotDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	bid, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingMatrixBots().RetrieveOrganizationAlertingMatrixBot(ctx, org, bid)
	if err != nil {
		return nil, apiErr("get alert matrix bot", err)
	}
	return out, nil
}

// FindAlertMatrixBotByName returns the bot with that name, or ErrNotFound.
func (c *Client) FindAlertMatrixBotByName(ctx context.Context, orgID, name string) (*hyperfluid.MatrixBotDto, error) {
	bots, err := c.ListAlertMatrixBots(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return findByName(bots, name, func(b *hyperfluid.MatrixBotDto) string { return b.Name })
}

func (c *Client) CreateAlertMatrixBot(ctx context.Context, orgID string, body hyperfluid.MatrixBotBody) (*hyperfluid.MatrixBotDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingMatrixBots().CreateOrganizationAlertingMatrixBot(ctx, org, body)
	if err != nil {
		return nil, apiErr("create alert matrix bot", err)
	}
	return out, nil
}

// UpdateAlertMatrixBot replaces the bot.
func (c *Client) UpdateAlertMatrixBot(ctx context.Context, orgID, id string, body hyperfluid.MatrixBotBody) (*hyperfluid.MatrixBotDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	bid, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingMatrixBots().UpdateOrganizationAlertingMatrixBot(ctx, org, bid, body)
	if err != nil {
		return nil, apiErr("update alert matrix bot", err)
	}
	return out, nil
}

// ErrMatrixBotInUse is returned when a Matrix bot cannot be deleted because a
// channel still names it (409).
var ErrMatrixBotInUse = errors.New("hyperfluid: the Matrix bot is still named by an alert channel")

// DeleteAlertMatrixBot removes the bot. The API answers 409 while a channel
// still names it, which comes back as ErrMatrixBotInUse.
func (c *Client) DeleteAlertMatrixBot(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	bid, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.AlertingMatrixBots().DeleteOrganizationAlertingMatrixBot(ctx, org, bid)
	if status, body := answer(err); status == http.StatusConflict {
		return fmt.Errorf("%w: %s", ErrMatrixBotInUse, bytes.TrimSpace(body))
	}
	return ignoreNotFound(apiErr("delete alert matrix bot", err))
}

// ── Alert rules ───────────────────────────────────────────────────────────

func (c *Client) ListAlertRules(ctx context.Context, orgID string) ([]hyperfluid.AlertRuleDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertRules().Rules().List(ctx, org)
	if err != nil {
		return nil, apiErr("list alert rules", err)
	}
	return out, nil
}

// GetAlertRule returns the rule with that id, or ErrNotFound.
func (c *Client) GetAlertRule(ctx context.Context, orgID, id string) (*hyperfluid.AlertRuleDto, error) {
	rules, err := c.ListAlertRules(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return find(rules, func(r *hyperfluid.AlertRuleDto) bool { return r.ID.String() == id })
}

func (c *Client) CreateAlertRule(ctx context.Context, orgID string, body hyperfluid.AlertRuleBody) (*hyperfluid.AlertRuleDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertRules().Rules().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create alert rule", err)
	}
	return out, nil
}

func (c *Client) UpdateAlertRule(ctx context.Context, orgID, id string, body hyperfluid.AlertRuleBody) (*hyperfluid.AlertRuleDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	rid, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertRules().Rules().Update(ctx, org, rid, body)
	if err != nil {
		return nil, apiErr("update alert rule", err)
	}
	return out, nil
}

func (c *Client) DeleteAlertRule(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	rid, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.AlertRules().Rules().Delete(ctx, org, rid)
	return ignoreNotFound(apiErr("delete alert rule", err))
}

// ── Capacity thresholds ───────────────────────────────────────────────────

// GetAlertThresholds returns the effective thresholds of signal, or ErrNotFound
// when the signal has none that can be overridden.
func (c *Client) GetAlertThresholds(ctx context.Context, orgID, signal string) (*hyperfluid.SignalThresholdsDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingSettings().Thresholds().List(ctx, org)
	if err != nil {
		return nil, apiErr("list alert thresholds", err)
	}
	return findByName(out, signal, func(t *hyperfluid.SignalThresholdsDto) string { return t.Signal })
}

// SetAlertThresholds overrides both tiers of signal.
func (c *Client) SetAlertThresholds(ctx context.Context, orgID, signal string, warningPct, criticalPct int32) (*hyperfluid.SignalThresholdsDto, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AlertingSettings().Thresholds().Update(ctx, org, signal,
		hyperfluid.SetThresholdsBody{WarningPct: warningPct, CriticalPct: criticalPct})
	if err != nil {
		return nil, apiErr("set alert thresholds", err)
	}
	return out, nil
}

// ResetAlertThresholds drops the override of signal, which falls back to the
// platform defaults.
func (c *Client) ResetAlertThresholds(ctx context.Context, orgID, signal string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	_, err = c.api.AlertingSettings().Thresholds().Delete(ctx, org, signal)
	return ignoreNotFound(apiErr("reset alert thresholds", err))
}
