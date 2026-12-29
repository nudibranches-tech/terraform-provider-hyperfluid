// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"regexp"
	"sort"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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
)

// sftp_settings_resource.go — where the organization's SFTP front is reachable
// from, one setting applied to every storage zone, plus the read-only state of
// each zone's front. An organization has one: creating the resource writes the
// exposure, destroying it sets it back to `none`. Also the image signatures
// data source, the other organization-wide read added with it.

var (
	_ resource.Resource                = &sftpSettingsResource{}
	_ resource.ResourceWithConfigure   = &sftpSettingsResource{}
	_ resource.ResourceWithImportState = &sftpSettingsResource{}
	_ datasource.DataSource            = &sftpSettingsDataSource{}
	_ datasource.DataSource            = &imageSignaturesDataSource{}
)

// How long an apply waits for a newly exposed front to get its public endpoint.
const sftpExposureWaitTimeout = 3 * time.Minute

func NewSftpSettingsResource() resource.Resource {
	return &sftpSettingsResource{}
}

type sftpSettingsResource struct {
	p        *providerData
	interval time.Duration
	timeout  time.Duration
}

type sftpSettingsModel struct {
	ID       types.String `tfsdk:"id"`
	Exposure types.String `tfsdk:"exposure"`
	Zones    types.List   `tfsdk:"zones"`
}

type sftpZoneModel struct {
	ZoneID                        types.String `tfsdk:"zone_id"`
	Enabled                       types.Bool   `tfsdk:"enabled"`
	Exposure                      types.String `tfsdk:"exposure"`
	Endpoint                      types.String `tfsdk:"endpoint"`
	InternalEndpoint              types.String `tfsdk:"internal_endpoint"`
	PublicPort                    types.Int64  `tfsdk:"public_port"`
	HostKeyFingerprints           types.List   `tfsdk:"host_key_fingerprints"`
	ClientAddress                 types.String `tfsdk:"client_address"`
	SourceRestrictionsEnforceable types.Bool   `tfsdk:"source_restrictions_enforceable"`
}

var sftpZoneType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"zone_id": types.StringType, "enabled": types.BoolType, "exposure": types.StringType,
	"endpoint": types.StringType, "internal_endpoint": types.StringType, "public_port": types.Int64Type,
	"host_key_fingerprints": types.ListType{ElemType: types.StringType}, "client_address": types.StringType,
	"source_restrictions_enforceable": types.BoolType,
}}

const (
	sftpZoneIDDesc       = "Id of the storage zone (`default` for the primary)."
	sftpZoneEnabledDesc  = "Whether SFTP is on for the zone."
	sftpZoneExposureDesc = "Where the zone's front is reachable from: `none` or `tcp_route`."
	sftpEndpointDesc     = "Public `sftp://host:port`, once the front is published."
	sftpInternalDesc     = "In-cluster `host:port`, while SFTP is on."
	sftpPortDesc         = "Port allocated on the SFTP gateway, while the front is exposed."
	sftpHostKeysDesc     = "`SHA256:…` host-key fingerprints, for partners to pin."
	sftpClientAddrDesc   = "How the client address reaches the front: `preserved`, `proxy_protocol` or `untrusted`; null until published."
	sftpEnforceableDesc  = "Whether an account of this zone may carry `allowed_source_cidrs`."
	sftpZonesDesc        = "The SFTP front of each storage zone, the primary first."
)

func (r *sftpSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sftp_settings"
}

func (r *sftpSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	cs := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "The organization's SFTP settings: where its SFTP front is reachable from, applied to every " +
			"storage zone. An organization has one of these, so declare the resource once. Destroying it sets the " +
			"exposure back to `none`. Needs the organization's `sftp_enabled` feature.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The organization id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"exposure": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "`none`: reachable from inside the platform only. `tcp_route`: published on the " +
					"platform's SFTP gateway, on a port of its own.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(hyperfluid.SftpExposureNone), string(hyperfluid.SftpExposureTCPRoute),
				)},
			},
			"zones": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: sftpZonesDesc,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"zone_id":               cs(sftpZoneIDDesc),
					"enabled":               schema.BoolAttribute{Computed: true, MarkdownDescription: sftpZoneEnabledDesc},
					"exposure":              cs(sftpZoneExposureDesc),
					"endpoint":              cs(sftpEndpointDesc),
					"internal_endpoint":     cs(sftpInternalDesc),
					"public_port":           schema.Int64Attribute{Computed: true, MarkdownDescription: sftpPortDesc},
					"host_key_fingerprints": schema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: sftpHostKeysDesc},
					"client_address":        cs(sftpClientAddrDesc),
					"source_restrictions_enforceable": schema.BoolAttribute{
						Computed: true, MarkdownDescription: sftpEnforceableDesc,
					},
				}},
			},
		},
	}
}

func (r *sftpSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *sftpSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sftpSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := r.apply(ctx, plan.Exposure.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sftpSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan sftpSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state := r.apply(ctx, plan.Exposure.ValueString(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// apply writes the exposure and, for a published front, waits for its public
// endpoint. A front that is not published in time is a warning, not an error:
// the setting is saved, and the endpoint shows at the next refresh.
func (r *sftpSettingsResource) apply(ctx context.Context, exposure string, diags *diag.Diagnostics) sftpSettingsModel {
	settings, err := r.p.API.PatchSftpSettings(ctx, r.p.OrgID, hyperfluid.SftpExposure(exposure))
	if err != nil {
		addGatedError(diags, "Failed to save the SFTP settings", featureSFTP, err)
		return sftpSettingsModel{}
	}
	if exposure == string(hyperfluid.SftpExposureTCPRoute) {
		timeout := r.timeout
		if timeout == 0 {
			timeout = sftpExposureWaitTimeout
		}
		published, err := waitForReadyEvery(ctx, timeout, orDefaultInterval(r.interval), func() (*hyperfluid.SftpSettingsView, bool, error) {
			s, err := r.p.API.GetSftpSettings(ctx, r.p.OrgID)
			if err != nil {
				return nil, false, err
			}
			for _, z := range s.Zones {
				if z.Enabled && z.Endpoint == nil {
					return s, false, nil
				}
			}
			return s, true, nil
		})
		if err != nil {
			diags.AddWarning("The SFTP front is not published yet",
				"The exposure is saved, but a storage zone has no public endpoint yet: "+err.Error()+
					". `zones[*].endpoint` is filled at a later refresh.")
		} else {
			settings = published
		}
	}
	m, d := sftpSettingsFrom(ctx, r.p.OrgID, settings, exposure)
	diags.Append(d...)
	return m
}

func (r *sftpSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior sftpSettingsModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	settings, err := r.p.API.GetSftpSettings(ctx, r.p.OrgID)
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read the SFTP settings", featureSFTP, err)
		return
	}
	state, d := sftpSettingsFrom(ctx, r.p.OrgID, settings, prior.Exposure.ValueString())
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sftpSettingsResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	if _, err := r.p.API.PatchSftpSettings(ctx, r.p.OrgID, hyperfluid.SftpExposureNone); err != nil {
		addGatedError(&resp.Diagnostics, "Failed to reset the SFTP settings", featureSFTP, err)
	}
}

// ImportState accepts any id: the settings are the organization's.
func (r *sftpSettingsResource) ImportState(ctx context.Context, _ resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), r.p.OrgID)...)
}

// sftpExposureOf is the organization's exposure as its zones show it. The
// setting is one value written to every zone, so they normally agree; a zone
// that differs from prior (one added since, or changed outside Terraform) is
// the one reported, so that the next plan writes the setting again.
func sftpExposureOf(zones []hyperfluid.SftpZoneView, prior string) string {
	of := func(z hyperfluid.SftpZoneView) string {
		if z.Exposure == nil {
			return string(hyperfluid.SftpExposureNone)
		}
		return string(*z.Exposure)
	}
	for _, z := range zones {
		if of(z) != prior {
			return of(z)
		}
	}
	if prior == "" {
		return string(hyperfluid.SftpExposureNone)
	}
	return prior
}

func sftpSettingsFrom(ctx context.Context, orgID string, s *hyperfluid.SftpSettingsView, prior string) (sftpSettingsModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	zones := make([]sftpZoneModel, 0, len(s.Zones))
	for _, z := range s.Zones {
		keys, d := types.ListValueFrom(ctx, types.StringType, z.HostKeyFingerprints)
		diags.Append(d...)
		m := sftpZoneModel{
			ZoneID: types.StringValue(z.ZoneID), Enabled: types.BoolValue(z.Enabled),
			Exposure: types.StringNull(), Endpoint: optString(z.Endpoint), InternalEndpoint: optString(z.InternalEndpoint),
			PublicPort: optInt64FromInt32(z.PublicPort), HostKeyFingerprints: keys, ClientAddress: types.StringNull(),
			SourceRestrictionsEnforceable: types.BoolValue(z.SourceRestrictionsEnforceable),
		}
		if z.Exposure != nil {
			m.Exposure = types.StringValue(string(*z.Exposure))
		}
		if z.ClientAddress != nil {
			m.ClientAddress = types.StringValue(string(*z.ClientAddress))
		}
		zones = append(zones, m)
	}
	list, d := types.ListValueFrom(ctx, sftpZoneType, zones)
	diags.Append(d...)
	return sftpSettingsModel{
		ID: types.StringValue(orgID), Exposure: types.StringValue(sftpExposureOf(s.Zones, prior)), Zones: list,
	}, diags
}

// ── Data sources ───────────────────────────────────────────────────────────

func NewSftpSettingsDataSource() datasource.DataSource {
	return &sftpSettingsDataSource{}
}

type sftpSettingsDataSource struct {
	p *providerData
}

func (d *sftpSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sftp_settings"
}

func (d *sftpSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	cs := func(desc string) dsschema.StringAttribute {
		return dsschema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "The organization's SFTP settings and the state of each storage zone's SFTP front: its " +
			"endpoint and the host keys to hand to partners. Needs the organization's `sftp_enabled` feature.",
		Attributes: map[string]dsschema.Attribute{
			"id":       cs("The organization id."),
			"exposure": cs("Where the SFTP front is reachable from: `none` or `tcp_route`."),
			"zones": dsschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: sftpZonesDesc,
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"zone_id":               cs(sftpZoneIDDesc),
					"enabled":               dsschema.BoolAttribute{Computed: true, MarkdownDescription: sftpZoneEnabledDesc},
					"exposure":              cs(sftpZoneExposureDesc),
					"endpoint":              cs(sftpEndpointDesc),
					"internal_endpoint":     cs(sftpInternalDesc),
					"public_port":           dsschema.Int64Attribute{Computed: true, MarkdownDescription: sftpPortDesc},
					"host_key_fingerprints": dsschema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: sftpHostKeysDesc},
					"client_address":        cs(sftpClientAddrDesc),
					"source_restrictions_enforceable": dsschema.BoolAttribute{
						Computed: true, MarkdownDescription: sftpEnforceableDesc,
					},
				}},
			},
		},
	}
}

func (d *sftpSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *sftpSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	settings, err := d.p.API.GetSftpSettings(ctx, d.p.OrgID)
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read the SFTP settings", featureSFTP, err)
		return
	}
	prior := ""
	if len(settings.Zones) > 0 && settings.Zones[0].Exposure != nil {
		prior = string(*settings.Zones[0].Exposure)
	}
	m, diags := sftpSettingsFrom(ctx, d.p.OrgID, settings, prior)
	// The primary zone's exposure is the organization's, whatever another zone says.
	if prior != "" {
		m.Exposure = types.StringValue(prior)
	}
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

var imageDigestPattern = regexp.MustCompile(`^sha(256|512):[a-f0-9]{64,128}$`)

func NewImageSignaturesDataSource() datasource.DataSource {
	return &imageSignaturesDataSource{}
}

type imageSignaturesDataSource struct {
	p *providerData
}

type imageSignaturesModel struct {
	Digests    types.Set  `tfsdk:"digests"`
	Signatures types.List `tfsdk:"signatures"`
}

type imageSignatureModel struct {
	Digest  types.String `tfsdk:"digest"`
	Signed  types.Bool   `tfsdk:"signed"`
	Signers types.List   `tfsdk:"signers"`
}

var imageSignatureType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"digest": types.StringType, "signed": types.BoolType, "signers": types.ListType{ElemType: types.StringType},
}}

func (d *imageSignaturesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_image_signatures"
}

func (d *imageSignaturesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		MarkdownDescription: "Whether image manifest digests are signed, and by whom, as the organization's image trust " +
			"sees them. Use it to check an image before deploying it where the `signed_images_only` rule is on.",
		Attributes: map[string]dsschema.Attribute{
			"digests": dsschema.SetAttribute{
				ElementType: types.StringType, Required: true,
				MarkdownDescription: "Image manifest digests (`sha256:…`), at most 200.",
				Validators: []validator.Set{
					setvalidator.SizeBetween(1, 200),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(imageDigestPattern, "must be a `sha256:` or `sha512:` digest")),
				},
			},
			"signatures": dsschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "One entry per digest, sorted by digest.",
				NestedObject: dsschema.NestedAttributeObject{Attributes: map[string]dsschema.Attribute{
					"digest":  dsschema.StringAttribute{Computed: true, MarkdownDescription: "The digest."},
					"signed":  dsschema.BoolAttribute{Computed: true, MarkdownDescription: "Whether a trusted signature covers the digest."},
					"signers": dsschema.ListAttribute{ElementType: types.StringType, Computed: true, MarkdownDescription: "Who signed it."},
				}},
			},
		},
	}
}

func (d *imageSignaturesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *imageSignaturesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg imageSignaturesModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	digests, diags := setToStringSlice(ctx, cfg.Digests)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	signatures, err := d.p.API.ImageSignatures(ctx, d.p.OrgID, digests)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read image signatures", err.Error())
		return
	}
	sort.Slice(signatures, func(i, j int) bool { return signatures[i].Digest < signatures[j].Digest })
	out := make([]imageSignatureModel, 0, len(signatures))
	for _, s := range signatures {
		signers, dd := types.ListValueFrom(ctx, types.StringType, s.Signers)
		resp.Diagnostics.Append(dd...)
		out = append(out, imageSignatureModel{Digest: types.StringValue(s.Digest), Signed: types.BoolValue(s.Signed), Signers: signers})
	}
	list, dd := types.ListValueFrom(ctx, imageSignatureType, out)
	resp.Diagnostics.Append(dd...)
	cfg.Signatures = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &cfg)...)
}
