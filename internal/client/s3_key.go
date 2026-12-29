// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// S3 access keys are long-lived credentials minted by an environment's S3
// gateway for a service account. The secret is returned once, at issue; the
// key ledger is per (environment, storage zone), and zoneID "" is the
// environment's default zone.

func zoneParam(zoneID string) *string {
	if zoneID == "" {
		return nil
	}
	return &zoneID
}

func (c *Client) ListS3Keys(ctx context.Context, harborID, zoneID string) ([]hyperfluid.S3KeyListEntry, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.S3LongLivedKeys().S3Keys().List(ctx, harbor, &hyperfluid.S3LongLivedKeysS3KeysListOptions{ZoneID: zoneParam(zoneID)})
	if err != nil {
		return nil, apiErr("list S3 keys", err)
	}
	return out, nil
}

// GetS3Key returns a key's ledger entry by id, or ErrNotFound (no GET-by-id
// route, so it lists and matches). A revoked key is still listed, with
// active = false.
func (c *Client) GetS3Key(ctx context.Context, harborID, zoneID, keyID string) (*hyperfluid.S3KeyListEntry, error) {
	keys, err := c.ListS3Keys(ctx, harborID, zoneID)
	if err != nil {
		return nil, err
	}
	return find(keys, func(k *hyperfluid.S3KeyListEntry) bool { return k.ID.String() == keyID })
}

// IssueS3Key mints a key for an existing service account.
func (c *Client) IssueS3Key(ctx context.Context, harborID string, body hyperfluid.IssueS3KeyRequest) (*hyperfluid.IssuedS3Key, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.S3LongLivedKeys().S3Keys().Create(ctx, harbor, body)
	if err != nil {
		return nil, apiErr("issue S3 key", err)
	}
	return out, nil
}

// RevokeS3Key revokes a key, and with it every older key of the same service
// account in the same zone. ErrNotFound means the key is unknown or already
// revoked; the API does not tell the two apart.
func (c *Client) RevokeS3Key(ctx context.Context, harborID, zoneID, keyID string) (*hyperfluid.RevokedS3Key, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	key, err := parseUUID("key_id", keyID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.S3LongLivedKeys().S3Keys().Revoke(ctx, harbor, key, &hyperfluid.S3LongLivedKeysS3KeysRevokeOptions{ZoneID: zoneParam(zoneID)})
	if err != nil {
		return nil, apiErr("revoke S3 key", err)
	}
	return out, nil
}
