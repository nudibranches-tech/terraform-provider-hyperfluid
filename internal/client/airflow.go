// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Airflow environment ────────────────────────────────────────────────────

func (c *Client) CreateAirflow(ctx context.Context, orgID, harborID string, body hyperfluid.CreateAirflowCrdRequestBody) (*hyperfluid.AirflowResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Airflows().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create airflow", err)
	}
	return out, nil
}

// GetAirflow reads the DB projection: identity, tags, the resolved metadata
// cluster and the cached status. The fields the console does not cache
// (sleep_mode, egress, config, task quota, the live CR status) are on
// GetAirflowCrd, so a full read needs both.
func (c *Client) GetAirflow(ctx context.Context, orgID, instanceID string) (*hyperfluid.AirflowResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Airflows().Retrieve(ctx, org, inst)
	if err != nil {
		return nil, apiErr("get airflow", err)
	}
	return out, nil
}

// GetAirflowCrd reads the live CRD spec plus the operator-owned status. It is
// the only view carrying sleep_mode, the egress grants, the airflow.cfg
// overrides, the task-pod quota and the task namespace / network mode /
// unresolved allow-lists — none of which the DB projection echoes.
func (c *Client) GetAirflowCrd(ctx context.Context, orgID, instanceID string) (*hyperfluid.AirflowCrdSpecResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Airflows().RetrieveCrd(ctx, org, inst)
	if err != nil {
		return nil, apiErr("get airflow crd", err)
	}
	return out, nil
}

// FindAirflow resolves an environment's id by name within an environment's
// harbor, or ErrNotFound. Backs the data source.
func (c *Client) FindAirflow(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.Airflows().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list airflows", err)
	}
	m, err := findByName(out, name, func(x *hyperfluid.AirflowResponse) string {
		return x.Name
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}

// PatchAirflow applies a partial update. The body's replace-not-merge fields
// (egress, config) and its clearing sentinels are the caller's concern; see
// airflowResource.Update.
func (c *Client) PatchAirflow(ctx context.Context, orgID, instanceID string, body hyperfluid.PatchAirflowCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return err
	}
	err = c.api.Airflows().UpdateCrd(ctx, org, inst, body)
	return apiErr("patch airflow", err)
}

func (c *Client) DeleteAirflow(ctx context.Context, orgID, instanceID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return err
	}
	err = c.api.Airflows().DeleteCrd(ctx, org, inst)
	return ignoreNotFound(apiErr("delete airflow", err))
}
