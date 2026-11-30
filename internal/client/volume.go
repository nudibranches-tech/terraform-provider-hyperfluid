// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"
	"net/http"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

func (c *Client) CreateVolume(ctx context.Context, orgID, harborID string, body console.CreateVolumeCrdRequestBody) (*console.VolumeResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.CreateVolumeCrdWithResponse(ctx, org, harbor, body)
	if err != nil {
		return nil, err
	}
	if err := statusErr("create volume", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON201 == nil {
		return nil, fmt.Errorf("hyperfluid: create volume: empty response")
	}
	return resp.JSON201, nil
}

func (c *Client) GetVolume(ctx context.Context, orgID, volumeID string) (*console.VolumeResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", volumeID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetVolumeWithResponse(ctx, org, id)
	if err != nil {
		return nil, err
	}
	if err := statusErr("get volume", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hyperfluid: get volume: empty response")
	}
	return resp.JSON200, nil
}

// FindVolume resolves a volume by name within an environment, or ErrNotFound.
func (c *Client) FindVolume(ctx context.Context, orgID, harborID, name string) (*console.VolumeResponse, error) {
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
	resp, err := c.api.ListVolumesWithResponse(ctx, org, harbor, &console.ListVolumesParams{Search: &name, Limit: &limit})
	if err != nil {
		return nil, err
	}
	if err := statusErr("list volumes", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, ErrNotFound
	}
	return findByName(resp.JSON200.Data, name, func(v *console.VolumeResponse) string { return v.Name })
}

func (c *Client) PatchVolume(ctx context.Context, orgID, volumeID string, body console.PatchVolumeCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", volumeID)
	if err != nil {
		return err
	}
	resp, err := c.api.PatchVolumeCrdWithResponse(ctx, org, id, body)
	if err != nil {
		return err
	}
	return statusErr("patch volume", resp.StatusCode(), resp.Body)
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
	resp, err := c.api.DeleteVolumeCrdWithResponse(ctx, org, id)
	if err != nil {
		return err
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil
	}
	return statusErr("delete volume", resp.StatusCode(), resp.Body)
}
