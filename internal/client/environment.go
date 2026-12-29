// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// QuotaExceededError is a 403 the console answers with `code: QUOTA_EXCEEDED`:
// the organization's plan already holds as many of ResourceType as it allows.
// It matches ErrForbidden too, so callers that only test for a denial still do.
type QuotaExceededError struct {
	Op           string
	ResourceType string
	Current      int64
	Limit        int64
	Message      string
}

func (e *QuotaExceededError) Error() string {
	return fmt.Sprintf("hyperfluid: %s: %s", e.Op, e.Message)
}

func (e *QuotaExceededError) Is(target error) bool { return target == ErrForbidden }

// quotaErr reads a 403 body as a quota refusal, or returns nil when it is not one.
func quotaErr(op string, err error) error {
	status, body := answer(err)
	if status != http.StatusForbidden {
		return nil
	}
	var parsed struct {
		Code         string `json:"code"`
		Message      string `json:"message"`
		ResourceType string `json:"resource_type"`
		Current      int64  `json:"current"`
		Limit        int64  `json:"limit"`
	}
	if json.Unmarshal(body, &parsed) == nil && parsed.Code == "QUOTA_EXCEEDED" {
		return &QuotaExceededError{
			Op: op, ResourceType: parsed.ResourceType, Current: parsed.Current, Limit: parsed.Limit, Message: parsed.Message,
		}
	}
	return nil
}

// CreateEnvironment creates an environment and returns it once the platform
// reports it ready: the console waits for the Harbor CR before it answers.
func (c *Client) CreateEnvironment(ctx context.Context, orgID, name, slug string) (*hyperfluid.Harbor, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	const op = "create environment"
	out, err := c.api.Harbors().Crd().Create(ctx, org, hyperfluid.CreateHarborCrdRequestBody{Name: name, Slug: slug})
	if err != nil {
		if exceeded := quotaErr(op, err); exceeded != nil {
			return nil, exceeded
		}
		return nil, apiErr(op, err)
	}
	return out, nil
}

// GetEnvironmentBySlug returns the environment with that slug, or ErrNotFound.
func (c *Client) GetEnvironmentBySlug(ctx context.Context, orgID, slug string) (*hyperfluid.Harbor, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Harbors().List(ctx, org, &hyperfluid.HarborsListOptions{Slug: &slug})
	if err != nil {
		return nil, apiErr("list environments", err)
	}
	return find(out, func(h *hyperfluid.Harbor) bool { return h.Slug == slug })
}

// DeleteEnvironment deletes an environment and everything in it. The console
// answers once the deletion is accepted; the environment disappears later.
func (c *Client) DeleteEnvironment(ctx context.Context, orgID, slug string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	err = c.api.Harbors().Crd().Delete(ctx, org, slug)
	return apiErr("delete environment", err)
}
