// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// BackupTargetInput is the flat create input. The create API takes a
// discriminated `source` union: a set BucketName builds the `internal` variant
// (a bucket of the environment), otherwise the external S3 fields build the
// `external` one.
type BackupTargetInput struct {
	Name                      string
	BucketName                string
	EndpointURL               string
	DestinationPath           string
	AccessKeySecretName       string
	SecretAccessKeySecretName string
	Insecure                  *bool
	RetentionDays             *int32
	Description               *string
	Tags                      []string
}

func (c *Client) CreateBackupTarget(ctx context.Context, orgID, harborID string, in BackupTargetInput) (*hyperfluid.BackupTargetResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}

	source := hyperfluid.NewBackupTargetSourceRequestInternal(hyperfluid.BackupTargetSourceRequestInternalVariant{
		BucketName: in.BucketName,
	})
	if in.BucketName == "" {
		source = hyperfluid.NewBackupTargetSourceRequestExternal(hyperfluid.BackupTargetSourceRequestExternalVariant{
			EndpointURL:               in.EndpointURL,
			DestinationPath:           in.DestinationPath,
			AccessKeySecretName:       in.AccessKeySecretName,
			SecretAccessKeySecretName: in.SecretAccessKeySecretName,
		})
	}

	body := hyperfluid.CreateBackupTargetCrdRequestBody{
		Name:          in.Name,
		Source:        source,
		Insecure:      in.Insecure,
		RetentionDays: in.RetentionDays,
		Description:   in.Description,
	}
	if in.Tags != nil {
		body.Tags = in.Tags
	}

	out, err := c.api.BackupTargets().CreateCrd(ctx, org, harbor, body)
	if err != nil {
		return nil, apiErr("create backup target", err)
	}
	return out, nil
}

func (c *Client) GetBackupTarget(ctx context.Context, orgID, id string) (*hyperfluid.BackupTargetResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	bt, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.BackupTargets().Retrieve(ctx, org, bt)
	if err != nil {
		return nil, apiErr("get backup target", err)
	}
	return out, nil
}

// FindBackupTarget resolves a target's id by name within an environment, or
// ErrNotFound. Backs the data source.
func (c *Client) FindBackupTarget(ctx context.Context, orgID, harborID, name string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.BackupTargets().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list backup targets", err)
	}
	m, err := findByName(out, name, func(x *hyperfluid.BackupTargetResponse) string {
		return x.Name
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}

func (c *Client) PatchBackupTarget(ctx context.Context, orgID, id string, body hyperfluid.PatchBackupTargetCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	bt, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.BackupTargets().UpdateCrd(ctx, org, bt, body)
	return apiErr("patch backup target", err)
}

func (c *Client) DeleteBackupTarget(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	bt, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.BackupTargets().DeleteCrd(ctx, org, bt)
	return ignoreNotFound(apiErr("delete backup target", err))
}

// FindBackupTargetBySlug resolves the id of the target whose slug is given, or
// ErrNotFound. The slug is the name the platform reports wherever a resource
// names the backup target its volume points go to.
func (c *Client) FindBackupTargetBySlug(ctx context.Context, orgID, harborID, slug string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.BackupTargets().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list backup targets", err)
	}
	m, err := findByName(out, slug, func(x *hyperfluid.BackupTargetResponse) string {
		return x.Slug
	})
	if err != nil {
		return "", err
	}
	return m.ID.String(), nil
}
