// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"testing"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// nullableValue returns what n is set to, or the zero value when it is absent or
// null.
func nullableValue[T any](n *hyperfluid.Nullable[T]) T {
	v, _ := n.Get()
	return v
}

func rawJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
