// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"fmt"
	"strings"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Roles are organization-scoped permission bundles. The system roles (owner,
// editor, viewer) exist in every organization and refuse updates and deletes.

// ListRoles lists the organization's roles whose name contains name
// (case-insensitive), or all of them when name is empty.
func (c *Client) ListRoles(ctx context.Context, orgID, name string) ([]hyperfluid.Role, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	params := &hyperfluid.AuthorizationListRolesOptions{}
	if name != "" {
		params.Name = &name
	}
	out, err := c.api.Authorization().ListRoles(ctx, org, params)
	if err != nil {
		return nil, apiErr("list roles", err)
	}
	return out.Roles, nil
}

// FindRoleByName resolves a role by its name, unique within the organization.
// An exact match wins; otherwise a single case-insensitive match is accepted,
// since the platform compares system role names that way.
func (c *Client) FindRoleByName(ctx context.Context, orgID, name string) (*hyperfluid.Role, error) {
	roles, err := c.ListRoles(ctx, orgID, name)
	if err != nil {
		return nil, err
	}
	if r, err := findByName(roles, name, func(r *hyperfluid.Role) string { return r.Name }); err == nil {
		return r, nil
	}
	var matches []*hyperfluid.Role
	for i := range roles {
		if strings.EqualFold(roles[i].Name, name) {
			matches = append(matches, &roles[i])
		}
	}
	switch len(matches) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("hyperfluid: %d roles named %q differing only in case; use the exact name", len(matches), name)
	}
}

func (c *Client) GetRole(ctx context.Context, roleID string) (*hyperfluid.Role, error) {
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().RetrieveRole(ctx, role)
	if err != nil {
		return nil, apiErr("get role", err)
	}
	return out, nil
}

func (c *Client) CreateRole(ctx context.Context, orgID string, body hyperfluid.CreateRoleRequestBody) (*hyperfluid.Role, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	body.OrganizationID = org
	out, err := c.api.Authorization().CreateRole(ctx, body)
	if err != nil {
		return nil, apiErr("create role", err)
	}
	return out, nil
}

// UpdateRole replaces the role's name, color and description; an omitted
// color or description is cleared.
func (c *Client) UpdateRole(ctx context.Context, roleID string, body hyperfluid.UpdateRoleRequestBody) (*hyperfluid.Role, error) {
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().UpdateRole(ctx, role, body)
	if err != nil {
		return nil, apiErr("update role", err)
	}
	return out, nil
}

// DeleteRole deletes the role, its permission bundle and every binding of it.
// A role already gone is not an error.
func (c *Client) DeleteRole(ctx context.Context, roleID string) error {
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return err
	}
	err = c.api.Authorization().DeleteRole(ctx, role)
	return ignoreNotFound(apiErr("delete role", err))
}

// ListUserRoles lists the roles a user holds organization-wide.
func (c *Client) ListUserRoles(ctx context.Context, orgID, userID string) ([]hyperfluid.Role, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	user, err := parseUUID("user_id", userID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().ListOrganizationUserRoles(ctx, user, org)
	if err != nil {
		return nil, apiErr("list user roles", err)
	}
	return out, nil
}
