// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

// volume_backup.go — the two settings several resources share: the
// `volume_backup` choice (are the volumes backed up, and to which backup
// target) and the `port_forward` opt-in.

var volumeBackupType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"enabled":          types.BoolType,
	"backup_target_id": types.StringType,
}}

type volumeBackupModel struct {
	Enabled        types.Bool   `tfsdk:"enabled"`
	BackupTargetID types.String `tfsdk:"backup_target_id"`
}

// volumeBackupAttribute is the `volume_backup` attribute of a resource whose
// volumes are `what`. Left out, the platform's choice is kept and read back, so
// the organization's `volume_backups_required` rule never plans a change.
func volumeBackupAttribute(what string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "Whether " + what + " backed up, and where the restore points go. Left out at creation, " +
			"the platform decides: no backups, unless the organization's `volume_backups_required` security rule is on. " +
			"Left out afterwards, the current choice is kept: set `enabled = false` to turn backups off, which the " +
			"platform refuses while that rule is on.",
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		Attributes: map[string]schema.Attribute{
			"enabled": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "`true` backs the volumes up.",
			},
			"backup_target_id": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Id of a `hyperfluid_backup_target` of the same environment that receives the restore " +
					"points. It must be ready and the organization's own. Left out, they go to the platform's placement.",
			},
		},
	}
}

// volumeBackupDataSourceAttribute is the read-only `volume_backup`.
func volumeBackupDataSourceAttribute(what string) dsschema.SingleNestedAttribute {
	return dsschema.SingleNestedAttribute{
		Computed:            true,
		MarkdownDescription: "Whether " + what + " backed up, and where the restore points go.",
		Attributes: map[string]dsschema.Attribute{
			"enabled": dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the volumes are backed up."},
			"backup_target_id": dsschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Id of the backup target that receives the restore points, null for the platform's placement.",
			},
		},
	}
}

// volumeBackupInput converts a planned `volume_backup` into the API input, nil
// when it is null or unknown.
func volumeBackupInput(ctx context.Context, obj types.Object) (*console.VolumeBackupInput, diag.Diagnostics) {
	if obj.IsNull() || obj.IsUnknown() {
		return nil, nil
	}
	var m volumeBackupModel
	d := obj.As(ctx, &m, basetypes.ObjectAsOptions{})
	if d.HasError() {
		return nil, d
	}
	in := &console.VolumeBackupInput{Enabled: m.Enabled.ValueBool()}
	if !m.BackupTargetID.IsNull() && !m.BackupTargetID.IsUnknown() {
		id, err := uuid.Parse(m.BackupTargetID.ValueString())
		if err != nil {
			d.AddAttributeError(path.Root("volume_backup").AtName("backup_target_id"), "Invalid backup_target_id",
				"must be a UUID: "+err.Error())
			return nil, d
		}
		in.BackupTargetId = &id
	}
	return in, d
}

// volumeBackupChange is the `volume_backup` to send on an update: the planned
// choice when it differs from state, nil otherwise. The API replaces the whole
// choice, and leaves it alone when the field is absent.
func volumeBackupChange(ctx context.Context, plan, state types.Object) (*console.VolumeBackupInput, diag.Diagnostics) {
	if plan.IsUnknown() || plan.IsNull() || plan.Equal(state) {
		return nil, nil
	}
	return volumeBackupInput(ctx, plan)
}

// volumeBackupObject builds `volume_backup` from what a read reports: whether
// the volumes are backed up and the slug of the target the points go to. The
// API takes the target by id and reports it by slug, so the id is looked up in
// the environment. A read that does not report the choice (enabled nil) keeps
// prior. A target that no longer resolves to an id reads as null, so a
// configured id plans a change and the platform says what is wrong with it.
func volumeBackupObject(ctx context.Context, api *client.Client, orgID, env string, enabled *bool, target *string, prior types.Object) (types.Object, error) {
	if prior.IsUnknown() || prior.IsNull() {
		prior = types.ObjectNull(volumeBackupType.AttrTypes)
	}
	if enabled == nil {
		return prior, nil
	}
	targetID := types.StringNull()
	if target != nil && *target != "" {
		id, err := api.FindBackupTargetBySlug(ctx, orgID, env, *target)
		switch {
		case err == nil:
			targetID = types.StringValue(id)
		case errors.Is(err, client.ErrNotFound) || errors.Is(err, client.ErrForbidden):
			// A target this principal cannot list, or one deleted since.
		default:
			return prior, fmt.Errorf("resolving backup target %q: %w", *target, err)
		}
	}
	return types.ObjectValueMust(volumeBackupType.AttrTypes, map[string]attr.Value{
		"enabled": types.BoolValue(*enabled), "backup_target_id": targetID,
	}), nil
}

// portForwardAttribute is the `port_forward` opt-in of a resource, `what` being
// what a tunnel reaches and `permission` the permission key that opens one.
func portForwardAttribute(what, permission, rule string) schema.BoolAttribute {
	return schema.BoolAttribute{
		Optional: true, Computed: true,
		MarkdownDescription: "Whether principals holding `" + permission + "` on it may open `hfctl port-forward` tunnels to " +
			what + ". Defaults to false. `true` is refused while a platform administrator keeps " + rule + " off " +
			"(see `port_forward_allowed`).",
		Default: booldefault.StaticBool(false),
	}
}

// portForwardAllowedAttribute is the computed `port_forward_allowed`.
func portForwardAllowedAttribute() schema.BoolAttribute {
	return schema.BoolAttribute{
		Computed: true,
		MarkdownDescription: "Whether the platform allows port forwarding for this organization. While false, tunnels " +
			"stay closed whatever `port_forward` says.",
	}
}

func portForwardDataSourceAttributes() (dsschema.BoolAttribute, dsschema.BoolAttribute) {
	return dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether port forwarding is turned on for it."},
		dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the platform allows port forwarding for this organization."}
}

// portForwardCreate is the `port_forward` of a create request: sent only when
// on, so an unset opt-in is never written into the resource.
func portForwardCreate(v types.Bool) *bool {
	if v.ValueBool() {
		return ptr(true)
	}
	return nil
}

// portForwardChange is the `port_forward` of an update: sent only when it
// differs from state.
func portForwardChange(plan, state types.Bool) *bool {
	if plan.IsUnknown() || plan.IsNull() || plan.ValueBool() == state.ValueBool() {
		return nil
	}
	return boolPtr(plan)
}

// optBool maps an optional API bool to a tfsdk value, absent reading as false:
// a console that predates the field does not have the feature on.
func optBool(b *bool) types.Bool {
	return types.BoolValue(b != nil && *b)
}
