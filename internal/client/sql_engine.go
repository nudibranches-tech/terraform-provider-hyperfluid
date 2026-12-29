// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── SQL engine cluster (the API's data dock) ───────────────────────────────

func (c *Client) CreateDataDock(ctx context.Context, body hyperfluid.CreateDataDockRequestBody) (*hyperfluid.DataDockExternalResponseData, error) {
	out, err := c.api.DataDocks().CreateCrd(ctx, body)
	if err != nil {
		return nil, apiErr("create sql engine cluster", err)
	}
	return out, nil
}

// GetDataDock finds a cluster by id in the organization's list, or ErrNotFound:
// the external API has no read by id.
func (c *Client) GetDataDock(ctx context.Context, orgID, id string) (*hyperfluid.DataDock, error) {
	docks, err := c.listDataDocks(ctx, orgID, nil)
	if err != nil {
		return nil, err
	}
	return find(docks, func(d *hyperfluid.DataDock) bool { return d.ID.String() == id })
}

// FindDataDock resolves a cluster by its name within an environment, or ErrNotFound.
func (c *Client) FindDataDock(ctx context.Context, orgID, harborID, name string) (*hyperfluid.DataDock, error) {
	docks, err := c.listDataDocks(ctx, orgID, &name)
	if err != nil {
		return nil, err
	}
	return find(docks, func(d *hyperfluid.DataDock) bool { return d.HarborID.String() == harborID && d.Slug == name })
}

func (c *Client) listDataDocks(ctx context.Context, orgID string, slug *string) ([]hyperfluid.DataDock, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Orgs().DataDocks().List(ctx, org, &hyperfluid.OrgsDataDocksListOptions{Slug: slug})
	if err != nil {
		return nil, apiErr("list sql engine clusters", err)
	}
	return out, nil
}

func (c *Client) UpdateDataDock(ctx context.Context, id string, body hyperfluid.UpdateDataDockRequest) error {
	dock, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	_, err = c.api.DataDocks().Update(ctx, dock, body)
	return apiErr("update sql engine cluster", err)
}

func (c *Client) DeleteDataDock(ctx context.Context, id string) error {
	dock, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.DataDocks().DeleteCrd(ctx, dock)
	return ignoreNotFound(apiErr("delete sql engine cluster", err))
}

// GetDataDockExposure returns the exposure as written in the spec: nil when it
// was never set.
func (c *Client) GetDataDockExposure(ctx context.Context, id string) (*bool, error) {
	dock, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.SuperInternetExposureHandlers().RetrieveDataDockInternetExposure(ctx, dock)
	if err != nil {
		return nil, apiErr("get sql engine cluster exposure", err)
	}
	return out.ExposeToInternet, nil
}

func (c *Client) SetDataDockExposure(ctx context.Context, id string, exposed bool) error {
	dock, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.SuperInternetExposureHandlers().UpdateDataDockInternetExposure(ctx, dock,
		hyperfluid.UpdateDataDockInternetExposureRequestBody{ExposeToInternet: exposed})
	return apiErr("set sql engine cluster exposure", err)
}

// ── SQL engine catalog ─────────────────────────────────────────────────────

func (c *Client) CreateDataDockCatalog(ctx context.Context, dockID string, body hyperfluid.CreateDataDockCatalogRequest) error {
	dock, err := parseUUID("cluster_id", dockID)
	if err != nil {
		return err
	}
	_, err = c.api.SuperCatalogHandlers().CreateDataDockCatalog(ctx, dock, body)
	return apiErr("create sql engine catalog", err)
}

// GetDataDockCatalog finds a catalog by name in its cluster's list, or
// ErrNotFound (also when the cluster itself is gone).
func (c *Client) GetDataDockCatalog(ctx context.Context, dockID, name string) (*hyperfluid.DataDockCatalogInfo, error) {
	dock, err := parseUUID("cluster_id", dockID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.SuperCatalogHandlers().ListDataDockCatalogs(ctx, dock)
	if err != nil {
		return nil, apiErr("list sql engine catalogs", err)
	}
	return findByName(out, name, func(i *hyperfluid.DataDockCatalogInfo) string { return i.Name })
}

func (c *Client) DeleteDataDockCatalog(ctx context.Context, dockID, name string) error {
	dock, err := parseUUID("cluster_id", dockID)
	if err != nil {
		return err
	}
	err = c.api.SuperCatalogHandlers().DeleteDataDockCatalog(ctx, dock, name)
	return ignoreNotFound(apiErr("delete sql engine catalog", err))
}
