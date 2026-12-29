// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Principal types a grant or a role binding is keyed on. Group members are
// users or service accounts; grants and role bindings also take a group.
const (
	PrincipalUser           = "user"
	PrincipalServiceAccount = "service_account"
	PrincipalGroup          = "group"
)

// needs names the permission a route requires when its 403 does not: the
// authorization-management routes refuse with a bare "You are not authorized
// ..." that leaves the caller guessing what to ask an administrator for.
func needs(err error, permission string) error {
	if errors.Is(err, ErrForbidden) && strings.Contains(err.Error(), "You are not authorized") {
		return fmt.Errorf("%w (this call requires the %q permission)", err, permission)
	}
	return err
}

// ── Permission catalog and role bundles ──────────────────────────────────

func (c *Client) ListPermissions(ctx context.Context) ([]hyperfluid.PermissionCatalogEntry, error) {
	out, err := c.api.Authorization().ListPermissions(ctx)
	if err != nil {
		return nil, apiErr("list permissions", err)
	}
	return out, nil
}

func (c *Client) ListRolePermissions(ctx context.Context, roleID string) ([]hyperfluid.PermissionCatalogEntry, error) {
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().ListRolePermissions(ctx, role)
	if err != nil {
		return nil, needs(apiErr("list role permissions", err), "role:read")
	}
	return out, nil
}

// SetRolePermissions replaces the role's whole permission bundle; an empty
// list empties it.
func (c *Client) SetRolePermissions(ctx context.Context, roleID string, permissionIDs []uuid.UUID) error {
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return err
	}
	if permissionIDs == nil {
		permissionIDs = []uuid.UUID{}
	}
	err = c.api.Authorization().UpdateRolePermissions(ctx, role, hyperfluid.SetRolePermissionsRequestBody{PermissionIDs: permissionIDs})
	return needs(apiErr("set role permissions", err), "role:update")
}

// ── Groups ────────────────────────────────────────────────────────────────

func (c *Client) ListGroups(ctx context.Context, orgID string) ([]hyperfluid.Group, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().ListOrganizationGroups(ctx, org)
	if err != nil {
		return nil, needs(apiErr("list groups", err), "group:read")
	}
	return out, nil
}

// FindGroupByName resolves a group by its name, unique within the organization.
func (c *Client) FindGroupByName(ctx context.Context, orgID, name string) (*hyperfluid.Group, error) {
	groups, err := c.ListGroups(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return findByName(groups, name, func(g *hyperfluid.Group) string { return g.Name })
}

func (c *Client) GetGroup(ctx context.Context, orgID, groupID string) (*hyperfluid.Group, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().RetrieveOrganizationGroup(ctx, org, group)
	if err != nil {
		return nil, needs(apiErr("get group", err), "group:read")
	}
	return out, nil
}

func (c *Client) CreateGroup(ctx context.Context, orgID string, body hyperfluid.CreateGroupRequestBody) (*hyperfluid.Group, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().CreateOrganizationGroup(ctx, org, body)
	if err != nil {
		return nil, needs(apiErr("create group", err), "group:create")
	}
	return out, nil
}

func (c *Client) UpdateGroup(ctx context.Context, orgID, groupID string, body hyperfluid.UpdateGroupRequestBody) (*hyperfluid.Group, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().UpdateOrganizationGroup(ctx, org, group, body)
	if err != nil {
		return nil, needs(apiErr("update group", err), "group:update")
	}
	return out, nil
}

// DeleteGroup deletes the group and every grant bound to it. A group already
// gone is not an error.
func (c *Client) DeleteGroup(ctx context.Context, orgID, groupID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return err
	}
	err = c.api.Authorization().DeleteOrganizationGroup(ctx, org, group)
	return ignoreNotFound(needs(apiErr("delete group", err), "group:delete"))
}

// ── Group members ─────────────────────────────────────────────────────────

// ListGroupMembers returns ErrNotFound when the group itself is gone.
func (c *Client) ListGroupMembers(ctx context.Context, orgID, groupID string) ([]hyperfluid.GroupMember, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Authorization().ListOrganizationGroupMembers(ctx, org, group)
	if err != nil {
		return nil, needs(apiErr("list group members", err), "group:read")
	}
	return out, nil
}

// GetGroupMember returns the member, or ErrNotFound when either the group or
// the membership is gone.
func (c *Client) GetGroupMember(ctx context.Context, orgID, groupID, principalType, principalID string) (*hyperfluid.GroupMember, error) {
	members, err := c.ListGroupMembers(ctx, orgID, groupID)
	if err != nil {
		return nil, err
	}
	return find(members, func(m *hyperfluid.GroupMember) bool {
		return m.PrincipalType == principalType && m.PrincipalID.String() == principalID
	})
}

// AddGroupMember is idempotent: adding a member twice is a no-op.
func (c *Client) AddGroupMember(ctx context.Context, orgID, groupID, principalType, principalID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return err
	}
	err = c.api.Authorization().CreateOrganizationGroupMember(ctx, org, group, hyperfluid.AddGroupMemberRequestBody{
		PrincipalType: principalType,
		PrincipalID:   principal,
	})
	return needs(apiErr("add group member", err), "group:update")
}

// RemoveGroupMember is idempotent once the group exists; a group already gone
// is not an error either.
func (c *Client) RemoveGroupMember(ctx context.Context, orgID, groupID, principalType, principalID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	group, err := parseUUID("group_id", groupID)
	if err != nil {
		return err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return err
	}
	err = c.api.Authorization().DeleteOrganizationGroupMember(ctx, org, group, principalType, principal)
	return ignoreNotFound(needs(apiErr("remove group member", err), "group:update"))
}

// ── Organization users ────────────────────────────────────────────────────

// ListOrgUsers returns the organization's members with their org-wide roles.
func (c *Client) ListOrgUsers(ctx context.Context, orgID string) ([]hyperfluid.UserWithRoles, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.SuperOrganizationsListUsers().ListOrganizationUsers(ctx, org)
	err = apiErr("list organization users", err)
	if errors.Is(err, ErrForbidden) && !strings.Contains(err.Error(), "user:read") {
		return nil, fmt.Errorf("%w (this call requires the %q permission)", err, "user:read")
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FindOrgUserByEmail resolves a member by email, ignoring case and surrounding
// spaces. The API has no email filter, so it lists the members.
func (c *Client) FindOrgUserByEmail(ctx context.Context, orgID, email string) (*hyperfluid.UserWithRoles, error) {
	users, err := c.ListOrgUsers(ctx, orgID)
	if err != nil {
		return nil, err
	}
	want := strings.TrimSpace(email)
	var matches []*hyperfluid.UserWithRoles
	for i := range users {
		if strings.EqualFold(strings.TrimSpace(users[i].Email), want) {
			matches = append(matches, &users[i])
		}
	}
	switch len(matches) {
	case 0:
		return nil, ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return nil, fmt.Errorf("hyperfluid: %d organization members have the email %q", len(matches), want)
	}
}

// ── Role bindings ─────────────────────────────────────────────────────────

// RoleScope narrows a role binding. Every field is optional: an empty scope
// binds the role organization-wide.
type RoleScope struct {
	ScopePath    string
	ResourceUUID string
	ResourceType string
}

func (s RoleScope) params() (scopePath *string, resourceUUID *uuid.UUID, resourceType *string, err error) {
	if s.ScopePath != "" {
		scopePath = &s.ScopePath
	}
	if s.ResourceUUID != "" {
		u, err := parseUUID("resource_uuid", s.ResourceUUID)
		if err != nil {
			return nil, nil, nil, err
		}
		resourceUUID = &u
	}
	if s.ResourceType != "" {
		resourceType = &s.ResourceType
	}
	return scopePath, resourceUUID, resourceType, nil
}

// BindRole binds a role to a group, a service account or a user. Binding the
// same role at the same scope twice is a no-op.
func (c *Client) BindRole(ctx context.Context, orgID, principalType, principalID, roleID string, scope RoleScope) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return err
	}
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return err
	}
	scopePath, resourceUUID, resourceType, err := scope.params()
	if err != nil {
		return err
	}
	switch principalType {
	case PrincipalGroup:
		err = c.api.Authorization().UpdateOrganizationGroupRole(ctx, org, principal, role, &hyperfluid.AuthorizationUpdateOrganizationGroupRoleOptions{
			ScopePath: scopePath, ResourceUUID: resourceUUID, ResourceType: resourceType,
		})
		return needs(apiErr("bind role to group", err), "grant:create")
	case PrincipalServiceAccount:
		err = c.api.Authorization().UpdateOrganizationServiceAccountRole(ctx, org, principal, role, &hyperfluid.AuthorizationUpdateOrganizationServiceAccountRoleOptions{
			ScopePath: scopePath, ResourceUUID: resourceUUID, ResourceType: resourceType,
		})
		return needs(apiErr("bind role to service account", err), "service_account:update")
	case PrincipalUser:
		err = c.api.Authorization().UpdateOrganizationUserRole(ctx, principal, role, org, &hyperfluid.AuthorizationUpdateOrganizationUserRoleOptions{
			ScopePath: scopePath, ResourceUUID: resourceUUID, ResourceType: resourceType,
		})
		return apiErr("bind role to user", err)
	default:
		return fmt.Errorf("hyperfluid: a role cannot be bound to a %q", principalType)
	}
}

// UnbindRole removes the binding of the role at exactly scope.ScopePath. A
// binding already gone is not an error.
func (c *Client) UnbindRole(ctx context.Context, orgID, principalType, principalID, roleID string, scope RoleScope) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return err
	}
	role, err := parseUUID("role_id", roleID)
	if err != nil {
		return err
	}
	scopePath, resourceUUID, resourceType, err := scope.params()
	if err != nil {
		return err
	}
	var permission string
	switch principalType {
	case PrincipalGroup:
		permission = "grant:delete"
		err = c.api.Authorization().DeleteOrganizationGroupRole(ctx, org, principal, role, &hyperfluid.AuthorizationDeleteOrganizationGroupRoleOptions{
			ScopePath: scopePath, ResourceUUID: resourceUUID, ResourceType: resourceType,
		})
	case PrincipalServiceAccount:
		permission = "service_account:update"
		err = c.api.Authorization().DeleteOrganizationServiceAccountRole(ctx, org, principal, role, &hyperfluid.AuthorizationDeleteOrganizationServiceAccountRoleOptions{
			ScopePath: scopePath, ResourceUUID: resourceUUID, ResourceType: resourceType,
		})
	case PrincipalUser:
		permission = "user:update"
		err = c.api.Authorization().DeleteOrganizationUserRole(ctx, principal, role, org, &hyperfluid.AuthorizationDeleteOrganizationUserRoleOptions{
			ScopePath: scopePath,
		})
	default:
		return fmt.Errorf("hyperfluid: a role cannot be bound to a %q", principalType)
	}
	// On a 404 the principal or the role is gone, and the binding with it.
	return ignoreNotFound(needs(apiErr("unbind role", err), permission))
}

// FindRoleBinding returns the grant a role binding is stored as. Bindings have
// no id of their own: one is the principal's grant carrying role_id, at
// exactly that scope_path and resource_uuid.
func (c *Client) FindRoleBinding(ctx context.Context, orgID, principalType, principalID, roleID string, scope RoleScope) (*hyperfluid.Grant, error) {
	grants, err := c.ListGrants(ctx, orgID, principalType, principalID)
	if err != nil {
		return nil, err
	}
	return find(grants, func(g *hyperfluid.Grant) bool {
		return g.PermissionID == nil && g.RoleID != nil && g.RoleID.String() == roleID &&
			deref(g.ScopePath) == scope.ScopePath && uuidString(g.ResourceUUID) == scope.ResourceUUID
	})
}

// ── Grants ────────────────────────────────────────────────────────────────

// ListGrants lists the grants held directly by one principal, role bindings
// included. A principal that no longer exists holds none.
func (c *Client) ListGrants(ctx context.Context, orgID, principalType, principalID string) ([]hyperfluid.Grant, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return nil, err
	}
	var grants []hyperfluid.Grant
	switch principalType {
	case PrincipalUser:
		grants, err = c.api.Authorization().ListOrganizationUserGrants(ctx, org, principal)
	case PrincipalServiceAccount:
		grants, err = c.api.Authorization().ListOrganizationServiceAccountGrants(ctx, org, principal)
	case PrincipalGroup:
		grants, err = c.api.Authorization().ListOrganizationGroupGrants(ctx, org, principal)
	default:
		return nil, fmt.Errorf("hyperfluid: unknown principal type %q", principalType)
	}
	if err != nil {
		return nil, needs(apiErr("list grants", err), "grant:read")
	}
	return grants, nil
}

// GetGrant returns a grant by id, or ErrNotFound. There is no GET-by-id route,
// so it lists the principal's grants and matches.
func (c *Client) GetGrant(ctx context.Context, orgID, principalType, principalID, grantID string) (*hyperfluid.Grant, error) {
	grants, err := c.ListGrants(ctx, orgID, principalType, principalID)
	if err != nil {
		return nil, err
	}
	return find(grants, func(g *hyperfluid.Grant) bool { return g.ID.String() == grantID })
}

func (c *Client) CreateGrant(ctx context.Context, orgID, principalType, principalID string, body hyperfluid.CreateGrantRequestBody) (*hyperfluid.Grant, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	principal, err := parseUUID("principal_id", principalID)
	if err != nil {
		return nil, err
	}
	var grant *hyperfluid.Grant
	switch principalType {
	case PrincipalUser:
		grant, err = c.api.Authorization().CreateOrganizationUserGrant(ctx, org, principal, body)
	case PrincipalServiceAccount:
		grant, err = c.api.Authorization().CreateOrganizationServiceAccountGrant(ctx, org, principal, body)
	case PrincipalGroup:
		grant, err = c.api.Authorization().CreateOrganizationGroupGrant(ctx, org, principal, body)
	default:
		return nil, fmt.Errorf("hyperfluid: unknown principal type %q", principalType)
	}
	if err != nil {
		return nil, needs(apiErr("create grant", err), "grant:create")
	}
	return grant, nil
}

// DeleteGrant deletes a grant. A grant already gone is not an error.
func (c *Client) DeleteGrant(ctx context.Context, orgID, grantID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	grant, err := parseUUID("grant_id", grantID)
	if err != nil {
		return err
	}
	err = c.api.Authorization().DeleteOrganizationGrant(ctx, org, grant)
	return ignoreNotFound(needs(apiErr("delete grant", err), "grant:delete"))
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func uuidString(u *uuid.UUID) string {
	if u == nil {
		return ""
	}
	return u.String()
}
