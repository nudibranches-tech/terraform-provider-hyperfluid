// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Nextflow environment ───────────────────────────────────────────────────

func (c *Client) CreateNextflow(ctx context.Context, orgID, harborID string, body hyperfluid.CreateNextflowCrdRequestBody) (*hyperfluid.NextflowResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Nextflow().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create nextflow", err)
	}
	return out, nil
}

// GetNextflow reads the DB projection: identity, description, tags and the
// cached phase.
func (c *Client) GetNextflow(ctx context.Context, orgID, nextflowID string) (*hyperfluid.NextflowResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", nextflowID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Nextflow().Retrieve(ctx, org, id)
	if err != nil {
		return nil, apiErr("get nextflow", err)
	}
	return out, nil
}

// GetNextflowCrd reads the live spec and the operator's status.
func (c *Client) GetNextflowCrd(ctx context.Context, orgID, nextflowID string) (*hyperfluid.NextflowCrdResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", nextflowID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Nextflow().RetrieveCrd(ctx, org, id)
	if err != nil {
		return nil, apiErr("get nextflow spec", err)
	}
	return out, nil
}

// FindNextflow resolves an environment's Nextflow deployment by name, or
// ErrNotFound.
func (c *Client) FindNextflow(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.Nextflow().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list nextflows", err)
	}
	n, err := findByName(out, name, func(x *hyperfluid.NextflowResponse) string { return x.Name })
	if err != nil {
		return "", err
	}
	return n.ID.String(), nil
}

// PatchNextflow sends body, with each field named in nulls set to JSON null:
// the generated type omits a nil field, and only an explicit null clears scm.
func (c *Client) PatchNextflow(ctx context.Context, orgID, nextflowID string, body hyperfluid.PatchNextflowCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", nextflowID)
	if err != nil {
		return err
	}
	err = c.api.Nextflow().UpdateCrd(ctx, org, id, body)
	return apiErr("patch nextflow", err)
}

func (c *Client) DeleteNextflow(ctx context.Context, orgID, nextflowID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", nextflowID)
	if err != nil {
		return err
	}
	err = c.api.Nextflow().DeleteCrd(ctx, org, id)
	return ignoreNotFound(apiErr("delete nextflow", err))
}
