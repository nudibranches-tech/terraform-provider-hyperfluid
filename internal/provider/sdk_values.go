// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// nullable sets an optional field of a PATCH body: a nil v leaves the field out,
// which keeps the value the API has. Use hyperfluid.ExplicitNull to clear it.
func nullable[T any](v *T) *hyperfluid.Nullable[T] {
	if v == nil {
		return nil
	}
	return hyperfluid.NewNullable(*v)
}

// nullablePtr returns what n is set to, or nil when it is absent or null.
func nullablePtr[T any](n *hyperfluid.Nullable[T]) *T {
	v, ok := n.Get()
	if !ok {
		return nil
	}
	return &v
}

// listValue returns the list or map v points to. The SDK leaves a nil one out of
// a request and sends an empty one as it is.
func listValue[T any](v *T) T {
	if v == nil {
		var none T
		return none
	}
	return *v
}

// listPtr is the reverse of listValue: nil for a list the API left out.
func listPtr[S ~[]E, E any](s S) *S {
	if s == nil {
		return nil
	}
	return &s
}
