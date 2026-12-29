// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ── Managed PostgreSQL cluster ─────────────────────────────────────────────

func (c *Client) CreateManagedPostgresql(ctx context.Context, orgID, harborID string, body hyperfluid.CreateManagedPostgresqlCrdRequestBody) (*hyperfluid.ManagedPostgresqlResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSqLs().Harbors().ManagedPostgresqls().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create managed postgresql", err)
	}
	return out, nil
}

func (c *Client) GetManagedPostgresql(ctx context.Context, orgID, instanceID string) (*hyperfluid.ManagedPostgresqlResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSqLs().ManagedPostgresqls().Retrieve(ctx, org, inst)
	if err != nil {
		return nil, apiErr("get managed postgresql", err)
	}
	return out, nil
}

// GetManagedPostgresqlSpec returns the desired CRD spec (the read-mapping source
// for spec-only fields like expose_to_internet that the status view does not echo).
// Only the /crd GET carries them.
func (c *Client) GetManagedPostgresqlSpec(ctx context.Context, orgID, instanceID string) (*hyperfluid.ManagedPostgresqlCrdSpecResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSqLs().ManagedPostgresqls().Crd().Retrieve(ctx, org, inst)
	if err != nil {
		return nil, apiErr("get managed postgresql spec", err)
	}
	return out, nil
}

// FindManagedPostgresql resolves a cluster's id by name within an environment,
// or ErrNotFound. Backs the data source.
func (c *Client) FindManagedPostgresql(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.ManagedPostgreSqLs().Harbors().ManagedPostgresqls().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list managed postgresqls", err)
	}
	m, err := findByName(out, name, func(x *hyperfluid.ManagedPostgresqlResponse) string {
		return x.Name
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}

func (c *Client) PatchManagedPostgresql(ctx context.Context, orgID, instanceID string, body hyperfluid.PatchManagedPostgresqlCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return err
	}
	err = c.api.ManagedPostgreSqLs().ManagedPostgresqls().Crd().Update(ctx, org, inst, body)
	return apiErr("patch managed postgresql", err)
}

func (c *Client) DeleteManagedPostgresql(ctx context.Context, orgID, instanceID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return err
	}
	err = c.api.ManagedPostgreSqLs().ManagedPostgresqls().Crd().Delete(ctx, org, inst)
	return ignoreNotFound(apiErr("delete managed postgresql", err))
}

// ── Managed PostgreSQL extensions ──────────────────────────────────────────

// GetManagedPostgresqlExtensions returns the platform catalog as it applies to
// one cluster, each entry joined with what was declared for it and what the
// operator last observed.
func (c *Client) GetManagedPostgresqlExtensions(ctx context.Context, orgID, instanceID string) (*hyperfluid.ManagedPostgresqlExtensionsResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSqLs().ManagedPostgresqls().Extensions().List(ctx, org, inst)
	if err != nil {
		return nil, apiErr("get managed postgresql extensions", err)
	}
	return out, nil
}

// SetManagedPostgresqlExtensions replaces a cluster's declared extension list.
// An installed extension left out of it stays installed (reported `unmanaged`);
// dropping one takes an explicit `ensure: absent` entry.
func (c *Client) SetManagedPostgresqlExtensions(ctx context.Context, orgID, instanceID string, extensions []hyperfluid.ExtensionRequestItem) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	inst, err := parseUUID("id", instanceID)
	if err != nil {
		return err
	}
	if extensions == nil {
		extensions = []hyperfluid.ExtensionRequestItem{}
	}
	err = c.api.ManagedPostgreSqLs().ManagedPostgresqls().Extensions().Update(ctx, org, inst,
		hyperfluid.SetManagedPostgresqlExtensionsRequestBody{Extensions: extensions})
	return apiErr("set managed postgresql extensions", err)
}

// ── Managed PostgreSQL user (sub-resource of a cluster) ────────────────────

func (c *Client) CreateManagedPostgresqlUser(ctx context.Context, orgID, clusterID string, body hyperfluid.CreateManagedPostgresqlUserCrdRequestBody) (*hyperfluid.ManagedPostgresqlUserResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	cluster, err := parseUUID("managed_postgresql", clusterID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSQLUsers().CreateCrd(ctx, org, cluster, body)
	if err != nil {
		return nil, apiErr("create managed postgresql user", err)
	}
	return out, nil
}

func (c *Client) GetManagedPostgresqlUser(ctx context.Context, orgID, clusterID, userID string) (*hyperfluid.ManagedPostgresqlUserResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	cluster, err := parseUUID("managed_postgresql", clusterID)
	if err != nil {
		return nil, err
	}
	user, err := parseUUID("id", userID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSQLUsers().RetrieveOrganizationManagedPostgresqlUser(ctx, org, cluster, user)
	if err != nil {
		return nil, apiErr("get managed postgresql user", err)
	}
	return out, nil
}

// FindManagedPostgresqlUser resolves a user by username within a cluster, or
// ErrNotFound. Returns the object (the data source's toModel needs it).
func (c *Client) FindManagedPostgresqlUser(ctx context.Context, orgID, clusterID, username string) (*hyperfluid.ManagedPostgresqlUserResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	cluster, err := parseUUID("managed_postgresql", clusterID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ManagedPostgreSQLUsers().ListOrganizationManagedPostgresqlUsers(ctx, org, cluster)
	if err != nil {
		return nil, apiErr("list managed postgresql users", err)
	}
	return findByName(out, username, func(u *hyperfluid.ManagedPostgresqlUserResponse) string {
		return u.Username
	})
}

func (c *Client) PatchManagedPostgresqlUser(ctx context.Context, orgID, clusterID, userID string, body hyperfluid.PatchManagedPostgresqlUserCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	cluster, err := parseUUID("managed_postgresql", clusterID)
	if err != nil {
		return err
	}
	user, err := parseUUID("id", userID)
	if err != nil {
		return err
	}
	err = c.api.ManagedPostgreSQLUsers().UpdateOrganizationManagedPostgresqlUserCrd(ctx, org, cluster, user, body)
	return apiErr("patch managed postgresql user", err)
}

func (c *Client) DeleteManagedPostgresqlUser(ctx context.Context, orgID, clusterID, userID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	cluster, err := parseUUID("managed_postgresql", clusterID)
	if err != nil {
		return err
	}
	user, err := parseUUID("id", userID)
	if err != nil {
		return err
	}
	err = c.api.ManagedPostgreSQLUsers().DeleteOrganizationManagedPostgresqlUserCrd(ctx, org, cluster, user)
	return ignoreNotFound(apiErr("delete managed postgresql user", err))
}
