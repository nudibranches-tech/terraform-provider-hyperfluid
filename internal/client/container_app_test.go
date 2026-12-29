// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/google/uuid"
	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

type jsonTransport string

func (b jsonTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(bytes.NewReader([]byte(b))),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}, nil
}

func TestFindContainerAppIDBySlugIgnoresDisplayNames(t *testing.T) {
	const (
		org    = "00000000-0000-0000-0000-000000000001"
		harbor = "00000000-0000-0000-0000-000000000002"
	)
	// The first app's display name is the second app's slug.
	list, err := json.Marshal([]hyperfluid.ContainerAppResponse{
		{ID: uuid.MustParse("00000000-0000-0000-0000-00000000000a"), Name: "web", Slug: "storefront", HarborID: uuid.MustParse(harbor), OrganizationID: uuid.MustParse(org)},
		{ID: uuid.MustParse("00000000-0000-0000-0000-00000000000b"), Name: "Web", Slug: "web", HarborID: uuid.MustParse(harbor), OrganizationID: uuid.MustParse(org)},
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New("http://console.invalid", &http.Client{Transport: jsonTransport(list)})
	if err != nil {
		t.Fatal(err)
	}

	got, err := c.FindContainerAppIDBySlug(context.Background(), org, harbor, "web")
	if err != nil {
		t.Fatal(err)
	}
	if want := "00000000-0000-0000-0000-00000000000b"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}

	if _, err := c.FindContainerAppIDBySlug(context.Background(), org, harbor, "Web"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a display name resolved an app: err = %v", err)
	}
}
