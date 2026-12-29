// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
)

type stubTransport struct {
	status int
	body   string
}

func (s stubTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: s.status,
		Body:       io.NopCloser(bytes.NewReader([]byte(s.body))),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}, nil
}

// findCache makes one API call against an API that always gives this answer.
func findCache(t *testing.T, status int, body string) error {
	t.Helper()
	c, err := New("http://console.invalid", &http.Client{Transport: stubTransport{status: status, body: body}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.GetKeyValueCache(t.Context(), "00000000-0000-0000-0000-000000000001", "00000000-0000-0000-0000-000000000002")
	return err
}

func TestErrorAnswersAreMapped(t *testing.T) {
	// The API's own 404 is a bare JSON string where the spec promises an object.
	for _, body := range []string{`"cache 'x' not found"`, `{"message":"cache 'x' not found"}`, `gone`} {
		if err := findCache(t, 404, body); !errors.Is(err, ErrNotFound) {
			t.Errorf("404 %s: err = %v, want ErrNotFound", body, err)
		}
	}
	if err := findCache(t, 403, `{"message":"nope"}`); !errors.Is(err, ErrForbidden) {
		t.Errorf("403: err = %v, want ErrForbidden", err)
	}
	if err := findCache(t, 200, `{`); err == nil || errors.Is(err, ErrNotFound) {
		t.Errorf("an answer that does not decode: err = %v, want its decoding error", err)
	}
}

func TestErrorBody(t *testing.T) {
	for in, want := range map[string]string{
		`"cache 'x' not found"`:                 `{"message":"cache 'x' not found"}`,
		`{"message":"nope","resource":"cache"}`: `{"message":"nope","resource":"cache"}`,
		`upstream exploded`:                     `upstream exploded`,
	} {
		if got := string(errorBody([]byte(in))); got != want {
			t.Errorf("errorBody(%s) = %s, want %s", in, got, want)
		}
	}
}
