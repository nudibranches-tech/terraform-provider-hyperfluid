// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// A service link carries no id and has no PATCH endpoint: it is addressed by the
// server-derived CRD name within its environment, and every field is immutable.

func (c *Client) CreateServiceLink(ctx context.Context, orgID, harborID string, body hyperfluid.CreateServiceLinkRequestBody) (*hyperfluid.ServiceLinkResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ServiceLinks().Create(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create service link", err)
	}
	return out, nil
}

func (c *Client) ListServiceLinks(ctx context.Context, orgID, harborID string) ([]hyperfluid.ServiceLinkResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ServiceLinks().List(ctx, org, harbor)
	if err != nil {
		return nil, apiErr("list service links", err)
	}
	return out, nil
}

// FindServiceLink resolves a link by its CRD name, or ErrNotFound. There is no
// GET-by-name endpoint, so the harbor listing is the whole read path.
func (c *Client) FindServiceLink(ctx context.Context, orgID, harborID, name string) (*hyperfluid.ServiceLinkResponse, error) {
	links, err := c.ListServiceLinks(ctx, orgID, harborID)
	if err != nil {
		return nil, err
	}
	return findByName(links, name, func(l *hyperfluid.ServiceLinkResponse) string { return l.Name })
}

// DeleteServiceLink treats a 404 as success — the link is gone, which is what
// the caller asked for.
func (c *Client) DeleteServiceLink(ctx context.Context, orgID, harborID, name string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	err = c.api.ServiceLinks().Delete(ctx, org, harbor, name)
	return ignoreNotFound(apiErr("delete service link", err))
}

// ContainerAppDeclaredPorts returns the (port, protocol) pairs an app publishes,
// so a link's chosen target ports can be checked before the API rejects them
// with a 400 whose body carries no usable message.
//
// A ServiceRef.name travels to the API verbatim and is resolved there as a
// slug, so the app is resolved by slug here too.
func (c *Client) ContainerAppDeclaredPorts(ctx context.Context, orgID, harborID, slug string) ([]hyperfluid.ServiceLinkPort, error) {
	id, err := c.FindContainerAppIDBySlug(ctx, orgID, harborID, slug)
	if err != nil {
		return nil, err
	}
	spec, err := c.GetContainerAppSpec(ctx, orgID, id)
	if err != nil {
		return nil, err
	}
	out := make([]hyperfluid.ServiceLinkPort, 0, len(spec.Ports))
	for _, p := range spec.Ports {
		out = append(out, hyperfluid.ServiceLinkPort{Port: p.ContainerPort, Protocol: string(p.Protocol)})
	}
	return out, nil
}
