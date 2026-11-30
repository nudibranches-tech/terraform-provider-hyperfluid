// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

func (c *Client) CreateSftpAccount(ctx context.Context, harborID string, body console.CreateSftpAccountRequest) (*console.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.CreateSftpAccountWithResponse(ctx, harbor, body)
	if err != nil {
		return nil, err
	}
	if err := statusErr("create SFTP account", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON201 == nil {
		return nil, fmt.Errorf("hyperfluid: create SFTP account: empty response")
	}
	return resp.JSON201, nil
}

func (c *Client) GetSftpAccount(ctx context.Context, harborID, accountID string) (*console.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetSftpAccountWithResponse(ctx, harbor, id)
	if err != nil {
		return nil, err
	}
	if err := statusErr("get SFTP account", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hyperfluid: get SFTP account: empty response")
	}
	return resp.JSON200, nil
}

// FindSftpAccount resolves an account by login within an environment, or
// ErrNotFound.
func (c *Client) FindSftpAccount(ctx context.Context, harborID, login string) (*console.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.ListSftpAccountsWithResponse(ctx, harbor)
	if err != nil {
		return nil, err
	}
	if err := statusErr("list SFTP accounts", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, ErrNotFound
	}
	return findByName(*resp.JSON200, login, func(a *console.SftpAccountView) string { return a.Login })
}

// PatchSftpAccountOptions carries what the generated body cannot say.
type PatchSftpAccountOptions struct {
	// LiftSourceRestriction sends `allowed_source_cidrs: null`, which removes
	// the restriction; an absent field leaves it alone.
	LiftSourceRestriction bool
}

func (c *Client) PatchSftpAccount(ctx context.Context, harborID, accountID string, body console.PatchSftpAccountRequest, opts PatchSftpAccountOptions) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	raw, err := patchSftpAccountBody(body, opts)
	if err != nil {
		return err
	}
	resp, err := c.api.PatchSftpAccountWithBodyWithResponse(ctx, harbor, id, "application/json", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	return statusErr("patch SFTP account", resp.StatusCode(), resp.Body)
}

// patchSftpAccountBody marshals body, then writes the explicit null opts asks for.
func patchSftpAccountBody(body console.PatchSftpAccountRequest, opts PatchSftpAccountOptions) ([]byte, error) {
	if !opts.LiftSourceRestriction {
		return json.Marshal(body)
	}
	if body.AllowedSourceCidrs != nil {
		return nil, fmt.Errorf("hyperfluid: patch SFTP account: a source restriction cannot be both set and lifted")
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	fields["allowed_source_cidrs"] = json.RawMessage("null")
	return json.Marshal(fields)
}

func (c *Client) DeleteSftpAccount(ctx context.Context, harborID, accountID string) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	resp, err := c.api.DeleteSftpAccountWithResponse(ctx, harbor, id)
	if err != nil {
		return err
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil
	}
	return statusErr("delete SFTP account", resp.StatusCode(), resp.Body)
}

func (c *Client) AddSftpKey(ctx context.Context, harborID, accountID string, body console.SftpKeyInput) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	resp, err := c.api.AddSftpKeyWithResponse(ctx, harbor, id, body)
	if err != nil {
		return err
	}
	return statusErr("add SFTP key", resp.StatusCode(), resp.Body)
}

func (c *Client) DeleteSftpKey(ctx context.Context, harborID, accountID, keyID string) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	account, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	key, err := parseUUID("key id", keyID)
	if err != nil {
		return err
	}
	resp, err := c.api.DeleteSftpKeyWithResponse(ctx, harbor, account, key)
	if err != nil {
		return err
	}
	if resp.StatusCode() == http.StatusNotFound {
		return nil
	}
	return statusErr("revoke SFTP key", resp.StatusCode(), resp.Body)
}

func (c *Client) GetSftpSettings(ctx context.Context, orgID string) (*console.SftpSettingsView, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.GetSftpSettingsWithResponse(ctx, org)
	if err != nil {
		return nil, err
	}
	if err := statusErr("get SFTP settings", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hyperfluid: get SFTP settings: empty response")
	}
	return resp.JSON200, nil
}

func (c *Client) PatchSftpSettings(ctx context.Context, orgID string, exposure console.SftpExposure) (*console.SftpSettingsView, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.PatchSftpSettingsWithResponse(ctx, org, console.PatchSftpSettingsRequest{Exposure: exposure})
	if err != nil {
		return nil, err
	}
	if err := statusErr("patch SFTP settings", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hyperfluid: patch SFTP settings: empty response")
	}
	return resp.JSON200, nil
}

// ImageSignatures reports, for each image manifest digest, whether it is
// signed and by whom.
func (c *Client) ImageSignatures(ctx context.Context, orgID string, digests []string) ([]console.DigestSignature, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	resp, err := c.api.DigestSignaturesHandlerWithResponse(ctx, org, console.DigestSignaturesRequest{Digests: digests})
	if err != nil {
		return nil, err
	}
	if err := statusErr("read image signatures", resp.StatusCode(), resp.Body); err != nil {
		return nil, err
	}
	if resp.JSON200 == nil {
		return nil, fmt.Errorf("hyperfluid: read image signatures: empty response")
	}
	return resp.JSON200.Signatures, nil
}
