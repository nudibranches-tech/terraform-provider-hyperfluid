// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

func (c *Client) CreateSftpAccount(ctx context.Context, harborID string, body hyperfluid.CreateSftpAccountRequest) (*hyperfluid.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Sftp().CreateHarborSftpAccount(ctx, harbor, body)
	if err != nil {
		return nil, apiErr("create SFTP account", err)
	}
	return out, nil
}

func (c *Client) GetSftpAccount(ctx context.Context, harborID, accountID string) (*hyperfluid.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Sftp().RetrieveHarborSftpAccount(ctx, harbor, id)
	if err != nil {
		return nil, apiErr("get SFTP account", err)
	}
	return out, nil
}

// FindSftpAccount resolves an account by login within an environment, or
// ErrNotFound.
func (c *Client) FindSftpAccount(ctx context.Context, harborID, login string) (*hyperfluid.SftpAccountView, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Sftp().ListHarborSftpAccounts(ctx, harbor)
	if err != nil {
		return nil, apiErr("list SFTP accounts", err)
	}
	return findByName(out, login, func(a *hyperfluid.SftpAccountView) string { return a.Login })
}

func (c *Client) PatchSftpAccount(ctx context.Context, harborID, accountID string, body hyperfluid.PatchSftpAccountRequest) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	_, err = c.api.Sftp().UpdateHarborSftpAccount(ctx, harbor, id, body)
	return apiErr("patch SFTP account", err)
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
	err = c.api.Sftp().DeleteHarborSftpAccount(ctx, harbor, id)
	return ignoreNotFound(apiErr("delete SFTP account", err))
}

func (c *Client) AddSftpKey(ctx context.Context, harborID, accountID string, body hyperfluid.SftpKeyInput) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	id, err := parseUUID("id", accountID)
	if err != nil {
		return err
	}
	_, err = c.api.Sftp().CreateHarborSftpAccountKey(ctx, harbor, id, body)
	return apiErr("add SFTP key", err)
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
	err = c.api.Sftp().DeleteHarborSftpAccountKey(ctx, harbor, account, key)
	return ignoreNotFound(apiErr("revoke SFTP key", err))
}

func (c *Client) GetSftpSettings(ctx context.Context, orgID string) (*hyperfluid.SftpSettingsView, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Sftp().Retrieve(ctx, org)
	if err != nil {
		return nil, apiErr("get SFTP settings", err)
	}
	return out, nil
}

func (c *Client) PatchSftpSettings(ctx context.Context, orgID string, exposure hyperfluid.SftpExposure) (*hyperfluid.SftpSettingsView, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Sftp().Update(ctx, org, hyperfluid.PatchSftpSettingsRequest{Exposure: exposure})
	if err != nil {
		return nil, apiErr("patch SFTP settings", err)
	}
	return out, nil
}

// ImageSignatures reports, for each image manifest digest, whether it is
// signed and by whom.
func (c *Client) ImageSignatures(ctx context.Context, orgID string, digests []string) ([]hyperfluid.DigestSignature, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ImageTrust().CreateDigest(ctx, org, hyperfluid.DigestSignaturesRequest{Digests: digests})
	if err != nil {
		return nil, apiErr("read image signatures", err)
	}
	return out.Signatures, nil
}
