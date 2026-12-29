// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// ErrNotFound is returned when the API responds 404. Resources use it for drift
// detection (Read → remove from state) and delete confirmation (poll GET until
// ErrNotFound).
var ErrNotFound = errors.New("hyperfluid: resource not found")

// ErrForbidden is returned when the API responds 403. A delete-confirmation poll
// treats it as success: the console resolves a resource's authz scope by looking
// the resource up, so once it is gone the scope no longer resolves and the read
// is denied rather than answered with a 404.
var ErrForbidden = errors.New("hyperfluid: forbidden")

// Client is a thin, stable wrapper over the Hyperfluid Go SDK. Resources depend
// on this surface for the calls they make, the errors they get and the lookups
// the API has no route for.
type Client struct {
	api     *hyperfluid.Client
	baseURL string
}

// New builds a Client for the API at endpoint, sending its requests through
// httpClient (which carries the authentication).
func New(endpoint string, httpClient *http.Client) (*Client, error) {
	base := strings.TrimRight(endpoint, "/")
	api := hyperfluid.New("", &hyperfluid.Options{
		ServerURL:  base,
		HTTPClient: withConflictRetry(httpClient),
		// Resources poll and report failures themselves, and some calls wait on
		// the platform for longer than the SDK's own limit.
		Timeout:    -1,
		MaxRetries: -1,
	})
	return &Client{api: api, baseURL: base}, nil
}

// withConflictRetry wraps the transport with the bounded retry of a
// concurrent-write 409.
func withConflictRetry(c *http.Client) *http.Client {
	next := c.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	out := *c
	out.Transport = conflictRetry{next: next}
	return &out
}

// BaseURL is the console URL the client sends its requests to, without a
// trailing slash. Resources that print a URL a browser loads from the console
// (the agent widget's script) build it from this.
func (c *Client) BaseURL() string {
	return c.baseURL
}

func parseUUID(field, s string) (uuid.UUID, error) {
	u, err := uuid.Parse(s)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("invalid %s %q: expected a UUID: %w", field, s, err)
	}
	return u, nil
}

// forbiddenMessage renders a 403 the way hfctl does: a denial is phrased
// "Missing permission '<key>' [on '<scope>']", and the caller usually cannot
// grant it themselves, so the permission and the person to ask are what matter.
// Any other 403 keeps the server's own message — a quota refusal already spells
// out the numbers, and the spec does not declare the fields it carries them in.
func forbiddenMessage(body []byte) string {
	var parsed struct {
		Message            string `json:"message"`
		RequiredPermission string `json:"required_permission"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil || parsed.Message == "" {
		return string(bytes.TrimSpace(body))
	}
	permission := parsed.RequiredPermission
	// Only mine the message when it is actually a denial: any other 403 — a quota
	// refusal, say — may hold an apostrophe that would read as a quoted key.
	if permission == "" && strings.HasPrefix(parsed.Message, "Missing permission") {
		if key, _ := quoted(parsed.Message); key != "" {
			permission = key
		}
	}
	if permission == "" {
		return parsed.Message
	}
	// The scope is the second quoted segment, absent for an org-wide denial.
	scope := ""
	if _, rest := quoted(parsed.Message); rest != "" {
		scope, _ = quoted(rest)
	}
	if scope != "" {
		return fmt.Sprintf("missing permission %q in %q; ask an organization administrator to grant it", permission, scope)
	}
	return fmt.Sprintf("missing permission %q; ask an organization administrator to grant it", permission)
}

// quoted returns the first single-quoted segment of s and the remainder after
// its closing quote.
func quoted(s string) (string, string) {
	start := strings.Index(s, "'")
	if start < 0 {
		return "", ""
	}
	rest := s[start+1:]
	end := strings.Index(rest, "'")
	if end < 0 {
		return "", ""
	}
	return rest[:end], rest[end+1:]
}

// statusErr maps a response status to ErrNotFound / a body-carrying error / nil.
func statusErr(op string, status int, body []byte) error {
	switch {
	case status == http.StatusNotFound:
		return ErrNotFound
	case status == http.StatusForbidden:
		return fmt.Errorf("%w: %s: %s", ErrForbidden, op, forbiddenMessage(body))
	// A 5xx keeps the exact same message but gets a type, so a poller can tell
	// "the ask failed" from "the resource answered" without parsing it. See
	// ServerError.
	case status >= 500:
		return &ServerError{Op: op, Status: status, Body: string(bytes.TrimSpace(body))}
	case status >= 400:
		return fmt.Errorf("hyperfluid: %s -> %d: %s", op, status, bytes.TrimSpace(body))
	default:
		return nil
	}
}

// ── Harbor (data source) ──────────────────────────────────────────────────

func (c *Client) ListHarbors(ctx context.Context, orgID string) ([]hyperfluid.Harbor, error) {
	org, err := parseUUID("organization_id", orgID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Harbors().List(ctx, org, nil)
	if err != nil {
		return nil, apiErr("list environments", err)
	}
	return out, nil
}

// FindEnv resolves an environment by slug or display name, or ErrNotFound. Envs
// are ambient (created out-of-band), so this is the lookup the env data source
// uses to turn a human-known name into the id resources scope against.
func (c *Client) FindEnv(ctx context.Context, orgID, name string) (*hyperfluid.Harbor, error) {
	envs, err := c.ListHarbors(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return find(envs, func(h *hyperfluid.Harbor) bool {
		return h.Slug == name || h.Name == name
	})
}

// ── Bucket (resource) ─────────────────────────────────────────────────────

// GetBucket reads the single-bucket detail view (HFBucketDetail) — the only
// shape that carries quota_gb/freeze_writes, per the read-mapping note.
func (c *Client) GetBucket(ctx context.Context, harborID, name string) (*hyperfluid.HfBucketDetail, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Buckets().Retrieve(ctx, harbor, name)
	if err != nil {
		return nil, apiErr("get bucket", err)
	}
	return out, nil
}

// CreateBucket places the bucket in zoneID, or the org's primary zone when
// zoneID is empty (the API resolves an omitted zone_id to "default").
func (c *Client) CreateBucket(ctx context.Context, harborID, name, zoneID string) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	body := hyperfluid.CreateHfBucketRequest{Name: name}
	if zoneID != "" {
		body.ZoneID = &zoneID
	}
	_, err = c.api.Buckets().Create(ctx, harbor, body)
	return apiErr("create bucket", err)
}

func (c *Client) PatchBucket(ctx context.Context, harborID, name string, body hyperfluid.PatchHfBucketRequest) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	_, err = c.api.Buckets().Update(ctx, harbor, name, body)
	return apiErr("patch bucket", err)
}

func (c *Client) DeleteBucket(ctx context.Context, harborID, name string) error {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return err
	}
	err = c.api.Buckets().Delete(ctx, harbor, name)
	return apiErr("delete bucket", err)
}

// ── Bucket credentials (data source) ──────────────────────────────────────

// GetBucketCredentials returns the derived S3 credentials (access key, secret
// key, endpoint) for a bucket. The console mints these from the environment's
// object-storage owner; they are sensitive, so the data source that surfaces
// them keeps the secret out of logs and callers must treat state as secret.
func (c *Client) GetBucketCredentials(ctx context.Context, harborID, bucketName string) (*hyperfluid.BucketCredentials, error) {
	harbor, err := parseUUID("environment", harborID)
	if err != nil {
		return nil, err
	}
	out, err := c.api.Buckets().ListCredentials(ctx, harbor, bucketName)
	if err != nil {
		return nil, apiErr("get bucket credentials", err)
	}
	return out, nil
}
