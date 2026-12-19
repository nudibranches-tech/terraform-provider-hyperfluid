// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

func TestManagedPostgresqlUserPermissionLevelsAreWireValues(t *testing.T) {
	for _, level := range managedPostgresqlUserPermissionLevels {
		if !console.PermissionLevel(level).Valid() {
			t.Errorf("permission level %q is not a value the API accepts", level)
		}
	}
	want := map[string]bool{"viewer": true, "editor": true, "writer": true}
	if len(managedPostgresqlUserPermissionLevels) != len(want) {
		t.Errorf("expected viewer, editor and writer, got %v", managedPostgresqlUserPermissionLevels)
	}
	for _, level := range managedPostgresqlUserPermissionLevels {
		if !want[level] {
			t.Errorf("unexpected level %q", level)
		}
	}
}

func TestManagedPostgresqlUserPermissionLevelValidator(t *testing.T) {
	s := resourceSchema(t, NewManagedPostgresqlUserResource()).Schema
	p := path.Root("permission_level")
	cfg := nullConfig(t, s, nil)
	for _, tc := range []struct {
		value   string
		wantErr bool
	}{
		{"viewer", false},
		{"editor", false},
		{"writer", false},
		{"owner", true},
		{"Writer", true},
		{"", true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			d := validateString(t, s, cfg, p, types.StringValue(tc.value))
			if got := d.HasError(); got != tc.wantErr {
				t.Errorf("error = %v, want %v (diagnostics: %v)", got, tc.wantErr, d)
			}
		})
	}
}

// TestManagedPostgresqlUserLevelChangeIsInPlace: moving an existing editor to
// writer must not plan a replacement. Recreating the user would drop the role
// and mint a new password; the platform applies a level change to the role it
// has, revoking what the previous level granted.
func TestManagedPostgresqlUserLevelChangeIsInPlace(t *testing.T) {
	s := resourceSchema(t, NewManagedPostgresqlUserResource()).Schema
	p := path.Root("permission_level")
	for _, change := range [][2]string{{"editor", "writer"}, {"viewer", "writer"}, {"writer", "editor"}} {
		if requiresReplaceString(t, s, p, types.StringValue(change[0]), types.StringValue(change[1])) {
			t.Errorf("%s → %s plans a replacement, want an in-place update", change[0], change[1])
		}
	}
}
