// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Compute Dock (Slurm cluster) ───────────────────────────────────────────

func (c *Client) CreateComputeDock(ctx context.Context, orgID, harborID string, body hyperfluid.CreateComputeDockCrdRequestBody) (*hyperfluid.ComputeDockResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ComputeDocks().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create compute dock", err)
	}
	return out, nil
}

// GetComputeDock reads the DB projection: identity, tags, endpoints and the
// phase and node counts the operator mirrors.
func (c *Client) GetComputeDock(ctx context.Context, orgID, dockID string) (*hyperfluid.ComputeDockResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", dockID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ComputeDocks().Retrieve(ctx, org, id)
	if err != nil {
		return nil, apiErr("get compute dock", err)
	}
	return out, nil
}

// GetComputeDockSpec reads the live CRD spec.
func (c *Client) GetComputeDockSpec(ctx context.Context, orgID, dockID string) (*hyperfluid.ComputeDockCrdSpecResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", dockID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ComputeDocks().RetrieveCrd(ctx, org, id)
	if err != nil {
		return nil, apiErr("get compute dock spec", err)
	}
	return out, nil
}

// FindComputeDock resolves a dock's id by name within an environment, or
// ErrNotFound.
func (c *Client) FindComputeDock(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.ComputeDocks().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list compute docks", err)
	}
	d, err := findByName(out, name, func(x *hyperfluid.ComputeDockResponse) string { return x.Name })
	if err != nil {
		return "", err
	}
	return d.ID.String(), nil
}

// PatchComputeDock returns the partitions the patch dropped from the spec;
// their nodes keep running until the operator prunes them.
func (c *Client) PatchComputeDock(ctx context.Context, orgID, dockID string, body hyperfluid.PatchComputeDockCrdRequestBody) ([]string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", dockID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ComputeDocks().UpdateCrd(ctx, org, id, body)
	if err != nil {
		return nil, apiErr("patch compute dock", err)
	}
	return out.OrphanedPartitions, nil
}

func (c *Client) DeleteComputeDock(ctx context.Context, orgID, dockID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", dockID)
	if err != nil {
		return err
	}
	err = c.api.ComputeDocks().DeleteCrd(ctx, org, id)
	return ignoreNotFound(apiErr("delete compute dock", err))
}
