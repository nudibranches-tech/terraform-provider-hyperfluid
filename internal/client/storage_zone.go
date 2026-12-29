// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Storage zone (data source) ────────────────────────────────────────────

// ListStorageZones returns the org's storage zones (the `cephZones` catalog
// joined with whether the org has enabled each one).
func (c *Client) ListStorageZones(ctx context.Context, orgID string) ([]hyperfluid.StorageZoneView, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.OrgStorage().ListOrganizationStorageZones(ctx, org)
	if err != nil {
		return nil, apiErr("list storage zones", err)
	}
	return out, nil
}

// FindStorageZone resolves a storage zone by its zone id (the stable catalog
// key), or ErrNotFound. Zones are ambient (defined in the cluster's cephZones
// catalog), so this is the lookup the data source uses.
func (c *Client) FindStorageZone(ctx context.Context, orgID, zoneID string) (*hyperfluid.StorageZoneView, error) {
	zones, err := c.ListStorageZones(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return find(zones, func(z *hyperfluid.StorageZoneView) bool {
		return z.ZoneID == zoneID
	})
}
