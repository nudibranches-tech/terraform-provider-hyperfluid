// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

func (c *Client) CreateVolume(ctx context.Context, orgID, harborID string, body hyperfluid.CreateVolumeCrdRequestBody) (*hyperfluid.VolumeResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Volumes().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create volume", err)
	}
	return out, nil
}

func (c *Client) GetVolume(ctx context.Context, orgID, volumeID string) (*hyperfluid.VolumeResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", volumeID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Volumes().Retrieve(ctx, org, id)
	if err != nil {
		return nil, apiErr("get volume", err)
	}
	return out, nil
}

// FindVolume resolves a volume by name within an environment, or ErrNotFound.
func (c *Client) FindVolume(ctx context.Context, orgID, harborID, name string) (*hyperfluid.VolumeResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	// The search is a substring match, so the exact name is picked from the page.
	limit := int64(200)
	out, err := c.api.Volumes().List(ctx, org, harbor, &hyperfluid.VolumesListOptions{Search: &name, Limit: &limit})
	if err != nil {
		return nil, apiErr("list volumes", err)
	}
	return findByName(out.Data, name, func(v *hyperfluid.VolumeResponse) string { return v.Name })
}

func (c *Client) PatchVolume(ctx context.Context, orgID, volumeID string, body hyperfluid.PatchVolumeCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", volumeID)
	if err != nil {
		return err
	}
	_, err = c.api.Volumes().UpdateCrd(ctx, org, id, body)
	return apiErr("patch volume", err)
}

func (c *Client) DeleteVolume(ctx context.Context, orgID, volumeID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", volumeID)
	if err != nil {
		return err
	}
	err = c.api.Volumes().DeleteCrd(ctx, org, id)
	return ignoreNotFound(apiErr("delete volume", err))
}
