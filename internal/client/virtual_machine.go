// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ErrGuestNotReady is a refused guest user: the virtual machine is not running,
// or its guest agent has not connected yet. Both clear on their own after a boot.
var ErrGuestNotReady = errors.New("hyperfluid: the virtual machine cannot take guest users yet")

// ── Virtual machine ────────────────────────────────────────────────────────

func (c *Client) CreateVirtualMachine(ctx context.Context, orgID, harborID string, body hyperfluid.CreateVirtualMachineCrdRequestBody) (*hyperfluid.VirtualMachineResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.VirtualMachines().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create virtual machine", err)
	}
	return out, nil
}

func (c *Client) GetVirtualMachine(ctx context.Context, orgID, vmID string) (*hyperfluid.VirtualMachineResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", vmID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.VirtualMachines().Retrieve(ctx, org, id)
	if err != nil {
		return nil, apiErr("get virtual machine", err)
	}
	return out, nil
}

// FindVirtualMachine resolves a virtual machine by name within an environment,
// or ErrNotFound.
func (c *Client) FindVirtualMachine(ctx context.Context, orgID, harborID, name string) (*hyperfluid.VirtualMachineResponse, error) {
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
	out, err := c.api.VirtualMachines().List(ctx, org, harbor, &hyperfluid.VirtualMachinesListOptions{Search: &name, Limit: &limit})
	if err != nil {
		return nil, apiErr("list virtual machines", err)
	}
	return findByName(out.Data, name, func(vm *hyperfluid.VirtualMachineResponse) string { return vm.Name })
}

func (c *Client) PatchVirtualMachine(ctx context.Context, orgID, vmID string, body hyperfluid.PatchVirtualMachineCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", vmID)
	if err != nil {
		return err
	}
	err = c.api.VirtualMachines().UpdateCrd(ctx, org, id, body)
	return apiErr("patch virtual machine", err)
}

func (c *Client) DeleteVirtualMachine(ctx context.Context, orgID, vmID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", vmID)
	if err != nil {
		return err
	}
	err = c.api.VirtualMachines().DeleteCrd(ctx, org, id)
	return ignoreNotFound(apiErr("delete virtual machine", err))
}

// GetVirtualMachineImageCatalog lists the images an environment can boot.
func (c *Client) GetVirtualMachineImageCatalog(ctx context.Context, orgID, harborID string) (*hyperfluid.VirtualMachineImageCatalog, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.VirtualMachines().RetrieveImageCatalog(ctx, org, harbor)
	if err != nil {
		return nil, apiErr("get virtual machine image catalog", err)
	}
	return out, nil
}

// ── Virtual machine guest user ─────────────────────────────────────────────

// CreateVirtualMachineUser wraps a refusal for a guest that is not up yet in
// ErrGuestNotReady, so the caller can wait for it.
func (c *Client) CreateVirtualMachineUser(ctx context.Context, orgID, vmID string, body hyperfluid.CreateVirtualMachineUserCrdRequestBody) (*hyperfluid.VirtualMachineUserResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	vm, err := parseUUID("virtual_machine", vmID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.VirtualMachineUsers().CreateCrd(ctx, org, vm, body)
	if status, answered := answer(err); status == http.StatusConflict && bytes.Contains(answered, []byte("guest users")) {
		return nil, fmt.Errorf("%w: %s", ErrGuestNotReady, bytes.TrimSpace(answered))
	}
	if err != nil {
		return nil, apiErr("create virtual machine user", err)
	}
	return out, nil
}

func (c *Client) GetVirtualMachineUser(ctx context.Context, orgID, vmID, userID string) (*hyperfluid.VirtualMachineUserResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	vm, err := parseUUID("virtual_machine", vmID)
	if err != nil {
		return nil, err
	}
	user, err := parseUUID("id", userID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.VirtualMachineUsers().RetrieveOrganizationVirtualMachineUser(ctx, org, vm, user)
	if err != nil {
		return nil, apiErr("get virtual machine user", err)
	}
	return out, nil
}

func (c *Client) DeleteVirtualMachineUser(ctx context.Context, orgID, vmID, userID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	vm, err := parseUUID("virtual_machine", vmID)
	if err != nil {
		return err
	}
	user, err := parseUUID("id", userID)
	if err != nil {
		return err
	}
	err = c.api.VirtualMachineUsers().DeleteOrganizationVirtualMachineUserCrd(ctx, org, vm, user)
	return ignoreNotFound(apiErr("delete virtual machine user", err))
}
