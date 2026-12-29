// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
)

// volume_resource.go — a block volume of an environment, attached to virtual
// machines as an extra disk. It is part of the virtual machines feature.

var (
	_ resource.Resource                = &volumeResource{}
	_ resource.ResourceWithConfigure   = &volumeResource{}
	_ resource.ResourceWithImportState = &volumeResource{}
	_ resource.ResourceWithModifyPlan  = &volumeResource{}
	_ datasource.DataSource            = &volumeDataSource{}
)

const volumeWaitTimeout = 10 * time.Minute

// `hfvol-<name>` must still fit a Kubernetes name.
var volumeNamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,55}[a-z0-9])?$`)

func NewVolumeResource() resource.Resource {
	return &volumeResource{}
}

type volumeResource struct {
	p        *providerData
	interval time.Duration
}

type volumeModel struct {
	ID            types.String `tfsdk:"id"`
	Env           types.String `tfsdk:"env"`
	Name          types.String `tfsdk:"name"`
	Description   types.String `tfsdk:"description"`
	SizeGib       types.Int64  `tfsdk:"size_gib"`
	VolumeBackend types.String `tfsdk:"volume_backend"`
	VolumeBackup  types.Object `tfsdk:"volume_backup"`

	Phase         types.String `tfsdk:"phase"`
	CapacityBytes types.Int64  `tfsdk:"capacity_bytes"`
	Expandable    types.Bool   `tfsdk:"expandable"`
	AttachedTo    types.String `tfsdk:"attached_to"`
}

func (r *volumeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (r *volumeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A block volume in an environment, which a virtual machine attaches as an extra disk. " +
			"Needs the organization's `virtual_machines_enabled` feature.\n\n" +
			"~> A volume only grows: a smaller `size_gib` is refused at plan time. A volume a virtual machine holds " +
			"cannot be destroyed until it is detached.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"env": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment id. Changing this forces a new volume.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name, a DNS label of at most 57 characters, unique in the environment. Changing this forces a new volume.",
				Validators:          []validator.String{stringvalidator.RegexMatches(volumeNamePattern, "must be a DNS label of at most 57 characters")},
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"description": schema.StringAttribute{
				Optional: true, MarkdownDescription: "Free-form description.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 500)},
			},
			"size_gib": schema.Int64Attribute{
				Required: true,
				MarkdownDescription: "Size in GiB, 1 to 65536. It can grow in place when the volume's backend supports it " +
					"(see `expandable`); it cannot shrink.",
				Validators: []validator.Int64{int64validator.Between(1, 65536)},
			},
			"volume_backend": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Volume backend the volume is placed on; it must be granted to the environment. " +
					"Left out, the platform chooses (the environment, organization or platform default) and its choice " +
					"is read back; null when the cluster's default storage class is used. Changing this forces a new volume.",
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplaceIfConfigured(),
				},
			},
			"volume_backup": volumeBackupAttribute("the volume is"),

			"phase":          schema.StringAttribute{Computed: true, MarkdownDescription: "Lifecycle phase: `Available`, or `Attached` while a virtual machine holds it."},
			"capacity_bytes": schema.Int64Attribute{Computed: true, MarkdownDescription: "Usable capacity in bytes, once the volume is bound."},
			"expandable":     schema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the volume can grow in place. Null until the platform has found out."},
			"attached_to":    schema.StringAttribute{Computed: true, MarkdownDescription: "Name of the virtual machine that holds the volume, null when none does."},
		},
	}
}

func (r *volumeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "expected *providerData")
		return
	}
	r.p = pd
}

// ModifyPlan refuses a shrink at plan time: the platform would refuse it at
// apply, and replacing the volume to honour it would lose its data.
func (r *volumeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	keepStateWhenUnchanged(req, resp)
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || plan.SizeGib.IsUnknown() || state.SizeGib.IsNull() {
		return
	}
	replaced := !plan.Env.Equal(state.Env) || !plan.Name.Equal(state.Name) ||
		(!plan.VolumeBackend.IsUnknown() && !plan.VolumeBackend.Equal(state.VolumeBackend))
	if !replaced && plan.SizeGib.ValueInt64() < state.SizeGib.ValueInt64() {
		resp.Diagnostics.AddAttributeError(path.Root("size_gib"), "A volume cannot shrink",
			fmt.Sprintf("The volume is %d GiB; `size_gib` can only grow. To get a smaller volume, create a new one and move the data.",
				state.SizeGib.ValueInt64()))
	}
}

func (r *volumeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := hyperfluid.CreateVolumeCrdRequestBody{
		Name:          plan.Name.ValueString(),
		Description:   stringPtr(plan.Description),
		SizeGib:       int32(plan.SizeGib.ValueInt64()),
		VolumeBackend: stringPtr(plan.VolumeBackend),
	}
	var d diag.Diagnostics
	body.VolumeBackup, d = volumeBackupInput(ctx, plan.VolumeBackup)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.p.API.CreateVolume(ctx, r.p.OrgID, plan.Env.ValueString(), body)
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to create volume", featureVMs, err)
		return
	}
	id := created.ID.String()
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	v, err := r.waitReady(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Volume did not become available", err.Error())
		return
	}
	state, err := r.modelFrom(ctx, v, plan.VolumeBackup)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read volume after create", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *volumeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	v, err := r.p.API.GetVolume(ctx, r.p.OrgID, prior.ID.ValueString())
	if errors.Is(err, client.ErrNotFound) || r.deniedBecauseGone(ctx, prior, err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read volume", featureVMs, err)
		return
	}
	state, err := r.modelFrom(ctx, v, prior.VolumeBackup)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read volume", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *volumeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state volumeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var body hyperfluid.PatchVolumeCrdRequestBody
	if !plan.Description.Equal(state.Description) {
		// An empty string clears the description.
		body.Description = nullable(orElse(stringPtr(plan.Description), ptr("")))
	}
	if !plan.SizeGib.Equal(state.SizeGib) {
		body.SizeGib = nullable(int32PtrFromInt64(plan.SizeGib))
	}
	backup, d := volumeBackupChange(ctx, plan.VolumeBackup, state.VolumeBackup)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	body.VolumeBackup = nullable(backup)
	id := state.ID.ValueString()
	if err := r.p.API.PatchVolume(ctx, r.p.OrgID, id, body); err != nil {
		addGatedError(&resp.Diagnostics, "Failed to update volume", featureVMs, err)
		return
	}
	v, err := r.waitReady(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError("Volume did not become available after update", err.Error())
		return
	}
	newState, err := r.modelFrom(ctx, v, plan.VolumeBackup)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read volume after update", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *volumeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state volumeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if err := r.p.API.DeleteVolume(ctx, r.p.OrgID, id); err != nil {
		addGatedError(&resp.Diagnostics, "Failed to delete volume", featureVMs, err)
		return
	}
	if err := pollGoneOn404Every(ctx, volumeWaitTimeout, orDefaultInterval(r.interval), func() error {
		_, err := r.p.API.GetVolume(ctx, r.p.OrgID, id)
		return err
	}); err != nil {
		resp.Diagnostics.AddError("Volume still present after delete", err.Error())
	}
}

func (r *volumeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// deniedBecauseGone tells a deleted volume from a refused read, as the virtual
// machine resource does: a 403 is checked against the environment's list.
func (r *volumeResource) deniedBecauseGone(ctx context.Context, prior volumeModel, err error) bool {
	if !errors.Is(err, client.ErrForbidden) || prior.Env.IsNull() || prior.Name.IsNull() {
		return false
	}
	v, findErr := r.p.API.FindVolume(ctx, r.p.OrgID, prior.Env.ValueString(), prior.Name.ValueString())
	if errors.Is(findErr, client.ErrNotFound) {
		return true
	}
	return findErr == nil && v.ID.String() != prior.ID.ValueString()
}

// waitReady waits for `Available`, or `Attached` for a volume a machine holds.
func (r *volumeResource) waitReady(ctx context.Context, id string) (*hyperfluid.VolumeResponse, error) {
	return waitForReadyEvery(ctx, volumeWaitTimeout, orDefaultInterval(r.interval), func() (*hyperfluid.VolumeResponse, bool, error) {
		v, err := r.p.API.GetVolume(ctx, r.p.OrgID, id)
		if err != nil {
			return nil, false, err
		}
		switch v.Phase {
		case hyperfluid.HfVolumePhaseFailed, hyperfluid.HfVolumePhaseLost:
			if msg := falseConditionMessage(v.Conditions); msg != "" {
				return nil, false, fmt.Errorf("the volume is %s: %s", v.Phase, msg)
			}
			return nil, false, fmt.Errorf("the volume entered the %s phase", v.Phase)
		case hyperfluid.HfVolumePhaseDeleting:
			return nil, false, errors.New("the volume is being deleted")
		}
		return v, v.Phase == hyperfluid.HfVolumePhaseAvailable || v.Phase == hyperfluid.HfVolumePhaseAttached, nil
	})
}

func (r *volumeResource) modelFrom(ctx context.Context, v *hyperfluid.VolumeResponse, priorBackup types.Object) (volumeModel, error) {
	backup, err := volumeBackupObject(ctx, r.p.API, r.p.OrgID, v.HarborID.String(), v.VolumeBackupEnabled, v.VolumeBackupTarget, priorBackup)
	if err != nil {
		return volumeModel{}, err
	}
	m := volumeModel{
		ID:            types.StringValue(v.ID.String()),
		Env:           types.StringValue(v.HarborID.String()),
		Name:          types.StringValue(v.Name),
		Description:   optNonEmpty(v.Description),
		SizeGib:       types.Int64Value(int64(v.SizeGib)),
		VolumeBackend: types.StringNull(),
		VolumeBackup:  backup,
		Phase:         types.StringValue(string(v.Phase)),
		CapacityBytes: types.Int64PointerValue(v.CapacityBytes),
		Expandable:    types.BoolPointerValue(v.Expandable),
		AttachedTo:    types.StringNull(),
	}
	if v.EffectiveVolumeBackend != nil {
		m.VolumeBackend = types.StringValue(v.EffectiveVolumeBackend.ID)
	}
	if v.Attachment != nil {
		m.AttachedTo = types.StringValue(v.Attachment.VirtualMachineName)
	}
	return m, nil
}

// ── Data source ────────────────────────────────────────────────────────────

func NewVolumeDataSource() datasource.DataSource {
	return &volumeDataSource{}
}

type volumeDataSource struct {
	p *providerData
}

func (d *volumeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_volume"
}

func (d *volumeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	cs := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "Look up a volume by name within an environment.",
		Attributes: map[string]dsschema.Attribute{
			"env":            dsschema.StringAttribute{Required: true, MarkdownDescription: "Environment id."},
			"name":           dsschema.StringAttribute{Required: true, MarkdownDescription: "Volume name."},
			"id":             cs("Volume id."),
			"description":    cs("Free-form description."),
			"size_gib":       dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Size in GiB."},
			"volume_backend": cs("Volume backend the volume sits on, null for the cluster's default storage class."),
			"volume_backup":  volumeBackupDataSourceAttribute("the volume is"),
			"phase":          cs("Lifecycle phase."),
			"capacity_bytes": dsschema.Int64Attribute{Computed: true, MarkdownDescription: "Usable capacity in bytes, once the volume is bound."},
			"expandable":     dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether the volume can grow in place."},
			"attached_to":    cs("Name of the virtual machine that holds the volume, null when none does."),
		},
	}
}

func (d *volumeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	pd, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", "expected *providerData")
		return
	}
	d.p = pd
}

func (d *volumeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg volumeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	env, name := cfg.Env.ValueString(), cfg.Name.ValueString()
	v, err := d.p.API.FindVolume(ctx, d.p.OrgID, env, name)
	if errors.Is(err, client.ErrNotFound) {
		resp.Diagnostics.AddError("Volume not found", "no volume named "+name+" in environment "+env)
		return
	}
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to look up volume", featureVMs, err)
		return
	}
	// The list does not carry the backup choice; the single read does.
	v, err = d.p.API.GetVolume(ctx, d.p.OrgID, v.ID.String())
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read volume", featureVMs, err)
		return
	}
	m, err := (&volumeResource{p: d.p}).modelFrom(ctx, v, types.ObjectNull(volumeBackupType.AttrTypes))
	if err != nil {
		resp.Diagnostics.AddError("Failed to read volume", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
