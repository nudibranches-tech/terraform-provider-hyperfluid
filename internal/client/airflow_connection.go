// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Airflow managed connection (sub-resource of an environment) ────────────
//
// Two identifiers matter here and they are not the same string. `conn_id` is
// what a DAG asks Airflow for; `name` is the connection CR's name, and it is
// the only one the API accepts in a URL. Every by-conn_id call therefore goes
// through FindAirflowConnection first, exactly as the data sources resolve a
// name into an id.

func (c *Client) CreateAirflowConnection(ctx context.Context, orgID, airflowID string, body hyperfluid.CreateAirflowConnectionRequest) (*hyperfluid.AirflowConnectionResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("airflow", airflowID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AirflowConnections().Connections().Create(ctx, org, inst, body)
	if err != nil {
		return nil, apiErr("create airflow connection", err)
	}
	return out, nil
}

// GetAirflowConnection reads one connection by its CR name — the identifier the
// API addresses it by, which FindAirflowConnection resolves from a conn_id.
func (c *Client) GetAirflowConnection(ctx context.Context, orgID, airflowID, connectionName string) (*hyperfluid.AirflowConnectionResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("airflow", airflowID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AirflowConnections().Connections().Retrieve(ctx, org, inst, connectionName)
	if err != nil {
		return nil, apiErr("get airflow connection", err)
	}
	return out, nil
}

func (c *Client) ListAirflowConnections(ctx context.Context, orgID, airflowID string) ([]hyperfluid.AirflowConnectionResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("airflow", airflowID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.AirflowConnections().Connections().List(ctx, org, inst)
	if err != nil {
		return nil, apiErr("list airflow connections", err)
	}
	return out, nil
}

// FindAirflowConnection resolves a connection by its user-facing conn_id, or
// ErrNotFound. The returned object carries the CR `name` every other call on
// this type needs.
func (c *Client) FindAirflowConnection(ctx context.Context, orgID, airflowID, connID string) (*hyperfluid.AirflowConnectionResponse, error) {
	connections, err := c.ListAirflowConnections(ctx, orgID, airflowID)
	if err != nil {
		return nil, err
	}
	return findByName(connections, connID, func(x *hyperfluid.AirflowConnectionResponse) string {
		return x.ConnID
	})
}

func (c *Client) PatchAirflowConnection(ctx context.Context, orgID, airflowID, connectionName string, body hyperfluid.PatchAirflowConnectionRequest) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("airflow", airflowID)
	if err != nil {
		return err
	}
	err = c.api.AirflowConnections().Connections().Update(ctx, org, inst, connectionName, body)
	return apiErr("patch airflow connection", err)
}

// DeleteAirflowConnection asks for the delete and reports what the API said: a
// 204, or a 404 for a connection that is already gone. It is deliberately not a
// confirmation that the object is gone — whatever a connection put in place is
// released by the object's finalizer (a scoped database role, an object-store
// identity, or the in-cluster path a Trino connection opened), so a caller that
// has to state whether anything is left behind polls a GET until it 404s (the
// resource's removeConnection does exactly that, for both its delete paths).
func (c *Client) DeleteAirflowConnection(ctx context.Context, orgID, airflowID, connectionName string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("airflow", airflowID)
	if err != nil {
		return err
	}
	err = c.api.AirflowConnections().Connections().Delete(ctx, org, inst, connectionName)
	return ignoreNotFound(apiErr("delete airflow connection", err))
}
