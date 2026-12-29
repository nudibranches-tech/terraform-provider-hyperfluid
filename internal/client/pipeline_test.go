// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// bodyRecorder keeps the body of the last request and answers an error.
type bodyRecorder struct{ sent string }

func (b *bodyRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, err := io.ReadAll(r.Body)
	b.sent = string(raw)
	return &http.Response{StatusCode: http.StatusBadRequest, Body: io.NopCloser(bytes.NewReader(nil)), Header: http.Header{}}, err
}

func TestCreatePipelineSendsTheBodyAsItIs(t *testing.T) {
	rec := &bodyRecorder{}
	c, err := New("http://console.invalid", &http.Client{Transport: rec})
	if err != nil {
		t.Fatal(err)
	}
	// Neither a property the SDK requires nor one it does not know is touched.
	_, _ = c.CreatePipeline(t.Context(), map[string]any{
		"type": "trino", "limit": json.Number("12345678901234567890"), "source": map[string]any{"a.b": nil},
	})
	if want := `{"limit":12345678901234567890,"source":{"a.b":null},"type":"trino"}`; rec.sent != want {
		t.Errorf("sent %s, want %s", rec.sent, want)
	}

	rec.sent = ""
	_, err = c.CreatePipeline(t.Context(), map[string]any{"type": "trino", "pipeline.name": "x"})
	if err == nil || !strings.Contains(err.Error(), "pipeline.name") || rec.sent != "" {
		t.Errorf("a dotted name: err = %v, sent %q, want it refused before the request", err, rec.sent)
	}
}
