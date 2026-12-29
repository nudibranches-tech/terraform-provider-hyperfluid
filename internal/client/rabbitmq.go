// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

func (c *Client) CreateRabbitMQ(ctx context.Context, orgID, harborID string, body hyperfluid.CreateHfRabbitMqCrdRequestBody) (*hyperfluid.HfRabbitMqResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.HfRabbitMqs().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create rabbitmq broker", err)
	}
	return out, nil
}

func (c *Client) GetRabbitMQ(ctx context.Context, orgID, brokerID string) (*hyperfluid.HfRabbitMqResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	broker, err := parseUUID("id", brokerID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.HfRabbitMqs().Retrieve(ctx, org, broker)
	if err != nil {
		return nil, apiErr("get rabbitmq broker", err)
	}
	return out, nil
}

// FindRabbitMQ resolves a broker's id by name within an environment, or
// ErrNotFound. Backs the data source.
func (c *Client) FindRabbitMQ(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.HfRabbitMqs().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list rabbitmq brokers", err)
	}
	// Matched on the slug, the broker's unique key in its environment. It equals
	// the name for brokers created through the console or Terraform.
	m, err := findByName(out, name, func(x *hyperfluid.HfRabbitMqResponse) string {
		return x.Slug
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}

// FindEnvSlug resolves an environment's slug from its id, or ErrNotFound. The
// broker's secret-manager paths are keyed by the environment slug, which the
// broker response does not carry.
func (c *Client) FindEnvSlug(ctx context.Context, orgID, harborID string) (string, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	envs, err := c.ListHarbors(ctx, orgID)
	if err != nil {
		return "", err
	}
	h, err := find(envs, func(h *hyperfluid.Harbor) bool { return h.ID == harbor })
	if err != nil {
		return "", err
	}
	return h.Slug, nil
}

func (c *Client) PatchRabbitMQ(ctx context.Context, orgID, brokerID string, body hyperfluid.PatchHfRabbitMqCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	broker, err := parseUUID("id", brokerID)
	if err != nil {
		return err
	}
	err = c.api.HfRabbitMqs().UpdateCrd(ctx, org, broker, body)
	return apiErr("patch rabbitmq broker", err)
}

func (c *Client) DeleteRabbitMQ(ctx context.Context, orgID, brokerID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	broker, err := parseUUID("id", brokerID)
	if err != nil {
		return err
	}
	err = c.api.HfRabbitMqs().DeleteCrd(ctx, org, broker)
	return ignoreNotFound(apiErr("delete rabbitmq broker", err))
}
