// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"net/http"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// Container apps are addressed by app id (uuid) for get/patch/delete, but
// created under a harbor.

// CreateContainerApp creates an app and returns its id. The console answers the
// create with the new app's id, which the spec does not declare; a console that
// sends none is older than display names, so the slug it was sent as `name`
// finds the app.
func (c *Client) CreateContainerApp(ctx context.Context, orgID, harborID string, body hyperfluid.CreateContainerAppCrdRequestBody) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	// The spec declares no body for the 201, and the console sends the app's id.
	var answered *http.Response
	err = c.api.ContainerApps().Crd().Create(ctx, org, harbor, body, hyperfluid.WithResponseInto(&answered))
	if err != nil {
		return "", apiErr("create container app", err)
	}
	var created struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(answered.Body).Decode(&created) == nil && created.ID != "" {
		return created.ID, nil
	}
	slug := body.Name
	if body.Slug != nil {
		slug = *body.Slug
	}
	return c.FindContainerAppIDBySlug(ctx, orgID, harborID, slug)
}

// FindContainerAppIDBySlug returns the id of the app with the given slug in the
// given harbor, or ErrNotFound if absent. The slug is an app's only unique key:
// several apps in a harbor may share a display name.
func (c *Client) FindContainerAppIDBySlug(ctx context.Context, orgID, harborID, slug string) (string, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return "", err
	}
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return "", err
	}
	out, err := c.api.ContainerApps().List(ctx, org, harbor, nil)
	if err != nil {
		return "", apiErr("list container apps", err)
	}
	app, err := findByName(out, slug, func(a *hyperfluid.ContainerAppResponse) string {
		return a.Slug
	})
	if err != nil {
		return "", err
	}
	return app.ID.String(), nil
}

// GetContainerAppStatus returns the runtime view (phase, replica counts,
// endpoint) — used for wait-for-ready and computed status attributes.
func (c *Client) GetContainerAppStatus(ctx context.Context, orgID, appID string) (*hyperfluid.ContainerAppResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ContainerApps().Retrieve(ctx, org, app)
	if err != nil {
		return nil, apiErr("get container app status", err)
	}
	return out, nil
}

// GetContainerAppSpec returns the desired spec (image, env, resource_version,
// tier-expanded cpu/mem) — the read-mapping source. Only the /crd GET carries it.
func (c *Client) GetContainerAppSpec(ctx context.Context, orgID, appID string) (*hyperfluid.ContainerAppCrdSpecResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.ContainerApps().Crd().Retrieve(ctx, org, app)
	if err != nil {
		return nil, apiErr("get container app spec", err)
	}
	return out, nil
}

func (c *Client) PatchContainerApp(ctx context.Context, orgID, appID string, body hyperfluid.PatchContainerAppCrdRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return err
	}
	err = c.api.ContainerApps().Crd().Update(ctx, org, app, body)
	return apiErr("patch container app", err)
}

// PatchContainerAppMetadata updates an app's display name, description and
// tags. They live outside the app's spec, so this takes no resource_version.
func (c *Client) PatchContainerAppMetadata(ctx context.Context, orgID, appID string, body hyperfluid.PatchContainerAppRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return err
	}
	_, err = c.api.ContainerApps().Update(ctx, org, app, body)
	return apiErr("update container app metadata", err)
}

func (c *Client) DeleteContainerApp(ctx context.Context, orgID, appID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return err
	}
	err = c.api.ContainerApps().Crd().Delete(ctx, org, app, nil)
	return ignoreNotFound(apiErr("delete container app", err))
}

// DetachImageSource removes an app's Git source. The app keeps running the image
// the source last resolved, which becomes its literal image.
func (c *Client) DetachImageSource(ctx context.Context, orgID, appID string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	app, err := parseUUID("id", appID)
	if err != nil {
		return err
	}
	err = c.api.ContainerAppsGitSource().ContainerApps().ImageSource().Detach(ctx, org, app, hyperfluid.DetachImageSourceRequest{})
	return apiErr("detach image source", err)
}
