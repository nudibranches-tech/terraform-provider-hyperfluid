// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// BuildSecretValue builds the `value` the platform stores for a given
// secret_type.
//
// Every type is sent as the bare value the platform stores and serves back:
// a JSON string for plaintext, the parsed document for json, the credential
// object for scm_credential. Releases up to 0.13.0 wrapped plaintext and json
// in a `{type, value}` envelope, which the platform stored as the value itself:
// a plaintext secret made that way could not be read back, and a json secret
// handed its consumers the envelope. The oci_registry_config type is not
// supported yet.
func BuildSecretValue(secretType, valueStr string) (json.RawMessage, error) {
	var value any
	switch secretType {
	case "plaintext":
		value = valueStr
	case "json":
		if err := json.Unmarshal([]byte(valueStr), &value); err != nil {
			return nil, fmt.Errorf("secret_type=json requires `value` to be valid JSON: %w", err)
		}
	case "scm_credential":
		credential, err := buildScmCredentialValue(valueStr)
		if err != nil {
			return nil, err
		}
		value = credential
	default:
		return nil, fmt.Errorf("secret_type %q is not supported yet (use plaintext, json or scm_credential)", secretType)
	}
	return json.Marshal(value)
}

// scmProviders are the Git hosts a credential can belong to.
var scmProviders = []string{"github", "gitlab", "forgejo"}

// buildScmCredentialValue checks a Git credential's JSON and returns it in the
// shape the platform stores: `{provider, username?, base_url?, token}`.
//
// Errors never quote a value: the input carries the token.
func buildScmCredentialValue(valueStr string) (map[string]interface{}, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(valueStr), &raw); err != nil {
		return nil, fmt.Errorf("secret_type=scm_credential requires `value` to be a JSON object " +
			"{\"provider\", \"token\", \"username\"?, \"base_url\"?}")
	}
	for key := range raw {
		switch key {
		case "provider", "username", "base_url", "token":
		default:
			return nil, fmt.Errorf("secret_type=scm_credential: unknown key %q (expected provider, username, base_url, token)", key)
		}
	}
	str := func(key string) (string, error) {
		field, ok := raw[key]
		if !ok {
			return "", nil
		}
		var v *string
		if err := json.Unmarshal(field, &v); err != nil {
			return "", fmt.Errorf("secret_type=scm_credential: %q must be a string", key)
		}
		if v == nil {
			return "", nil
		}
		return *v, nil
	}

	provider, err := str("provider")
	if err != nil {
		return nil, err
	}
	if !slices.Contains(scmProviders, provider) {
		return nil, fmt.Errorf("secret_type=scm_credential: \"provider\" must be one of %s", strings.Join(scmProviders, ", "))
	}
	token, err := str("token")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("secret_type=scm_credential: \"token\" is required")
	}
	out := map[string]interface{}{"provider": provider, "token": token}

	// Blank fields are left out, not sent empty, so the provider's own default
	// applies.
	username, err := str("username")
	if err != nil {
		return nil, err
	}
	if username = strings.TrimSpace(username); username != "" {
		out["username"] = username
	}
	baseURL, err := str("base_url")
	if err != nil {
		return nil, err
	}
	if baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/"); baseURL != "" {
		out["base_url"] = baseURL
	}
	return out, nil
}

func (c *Client) CreateSecret(ctx context.Context, orgID string, body hyperfluid.CreateSecretRequestBody) (*hyperfluid.SecretMetadataResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Secrets().Create(ctx, org, body)
	if err != nil {
		return nil, apiErr("create secret", err)
	}
	return out, nil
}

func (c *Client) GetSecret(ctx context.Context, orgID, id string) (*hyperfluid.SecretMetadataResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	sid, err := parseUUID("id", id)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Secrets().Retrieve(ctx, org, sid)
	if err != nil {
		return nil, apiErr("get secret", err)
	}
	return out, nil
}

func (c *Client) UpdateSecret(ctx context.Context, orgID, id string, body hyperfluid.UpdateSecretRequestBody) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	sid, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	_, err = c.api.Secrets().Update(ctx, org, sid, body)
	return apiErr("update secret", err)
}

func (c *Client) DeleteSecret(ctx context.Context, orgID, id string) error {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return err
	}
	sid, err := parseUUID("id", id)
	if err != nil {
		return err
	}
	err = c.api.Secrets().Delete(ctx, org, sid)
	return ignoreNotFound(apiErr("delete secret", err))
}

// FindSecretByName returns the metadata of the secret with the given name, or
// ErrNotFound. Used by the data source.
func (c *Client) FindSecretByName(ctx context.Context, orgID, name string) (*hyperfluid.SecretMetadataResponse, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Secrets().List(ctx, org, &hyperfluid.SecretsListOptions{Name: &name})
	if err != nil {
		return nil, apiErr("list secrets", err)
	}
	return findByName(out.Secrets, name, func(s *hyperfluid.SecretMetadataResponse) string {
		return s.Name
	})
}
