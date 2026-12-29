// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
)

// sftp_account_resource.go — an SFTP login homed in a bucket of an
// environment. Its public keys are added and revoked one by one by the API;
// the resource declares the whole set and reconciles it.

var (
	_ resource.Resource                = &sftpAccountResource{}
	_ resource.ResourceWithConfigure   = &sftpAccountResource{}
	_ resource.ResourceWithImportState = &sftpAccountResource{}
)

var sftpLoginPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func NewSftpAccountResource() resource.Resource {
	return &sftpAccountResource{}
}

type sftpAccountResource struct {
	p *providerData
}

type sftpAccountModel struct {
	ID                 types.String `tfsdk:"id"`
	Env                types.String `tfsdk:"env"`
	Login              types.String `tfsdk:"login"`
	Bucket             types.String `tfsdk:"bucket"`
	Prefix             types.String `tfsdk:"prefix"`
	Access             types.String `tfsdk:"access"`
	AllowedSourceCidrs types.Set    `tfsdk:"allowed_source_cidrs"`
	AuthorizedKeys     types.Set    `tfsdk:"authorized_keys"`

	ServiceAccountID               types.String `tfsdk:"service_account_id"`
	SourceRestrictionUnenforceable types.Bool   `tfsdk:"source_restriction_unenforceable"`
}

type sftpKeyModel struct {
	PublicKey types.String `tfsdk:"public_key"`
	Label     types.String `tfsdk:"label"`
}

var sftpKeyType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"public_key": types.StringType, "label": types.StringType,
}}

func (r *sftpAccountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_sftp_account"
}

func (r *sftpAccountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An SFTP account: a login that lands in a bucket of an environment, or in a directory of it, " +
			"and authenticates with SSH public keys. Needs the organization's `sftp_enabled` feature; where the SFTP " +
			"front is reachable from is set by `hyperfluid_sftp_settings`.\n\n" +
			"~> The account can only grant access the caller already holds on the bucket.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"env": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment id. Changing this forces a new account.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"login": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "SSH login name: lowercase letters, digits, `.`, `_` and `-`, at most 64 characters, " +
					"unique in the organization. Changing this forces a new account.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(sftpLoginPattern, "must match ^[a-z0-9][a-z0-9._-]{0,63}$"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"bucket": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of a bucket of the environment, the account's home.",
			},
			"prefix": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Directory of the bucket the login lands in, ending with `/`. Defaults to the whole bucket.",
				Default:             stringdefault.StaticString(""),
			},
			"access": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "What the login may do in its home: `upload_only`, `read_only` or `read_write`.",
				Validators: []validator.String{stringvalidator.OneOf(
					string(hyperfluid.SftpAccessUploadOnly), string(hyperfluid.SftpAccessReadOnly), string(hyperfluid.SftpAccessReadWrite),
				)},
			},
			"allowed_source_cidrs": schema.SetAttribute{
				ElementType: types.StringType, Optional: true,
				MarkdownDescription: "Source ranges the login is accepted from. Left out, any source is; an empty set " +
					"allows none. The platform refuses a restriction on a storage zone whose SFTP front cannot see the " +
					"client address (see `source_restrictions_enforceable` on `hyperfluid_sftp_settings`).",
			},
			"authorized_keys": schema.SetNestedAttribute{
				Required:            true,
				MarkdownDescription: "The public keys the login accepts, at least one. A key removed from the set is revoked.",
				Validators:          []validator.Set{setvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"public_key": schema.StringAttribute{
						Required:            true,
						MarkdownDescription: "One OpenSSH public key line, `ssh-ed25519` or `ecdsa-sha2-nistp256`.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
					"label": schema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Name shown beside the key. Left out, the key's own comment is shown.",
						Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
					},
				}},
			},

			"service_account_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Id of the platform-managed service account that holds the account's grants.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"source_restriction_unenforceable": schema.BoolAttribute{
				Computed: true,
				MarkdownDescription: "`true` when the account has a source restriction its storage zone cannot check: " +
					"every login is then refused.",
			},
		},
	}
}

func (r *sftpAccountResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *sftpAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan sftpAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, d := sftpKeysFrom(ctx, plan.AuthorizedKeys)
	resp.Diagnostics.Append(d...)
	cidrs, d := setToStringSlice(ctx, plan.AllowedSourceCidrs)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := hyperfluid.CreateSftpAccountRequest{
		Login:  plan.Login.ValueString(),
		Bucket: plan.Bucket.ValueString(),
		Prefix: stringPtr(plan.Prefix),
		Access: hyperfluid.SftpAccess(plan.Access.ValueString()),
	}
	for _, k := range keys {
		body.AuthorizedKeys = append(body.AuthorizedKeys, hyperfluid.SftpKeyInput{PublicKey: k.PublicKey.ValueString(), Label: stringPtr(k.Label)})
	}
	if !plan.AllowedSourceCidrs.IsNull() {
		// An empty set allows no source: it is sent as `[]`, never as null.
		if cidrs == nil {
			cidrs = []string{}
		}
		body.AllowedSourceCidrs = cidrs
	}
	created, err := r.p.API.CreateSftpAccount(ctx, plan.Env.ValueString(), body)
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to create SFTP account", featureSFTP, err)
		return
	}
	state, d := sftpAccountFrom(ctx, created, plan)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sftpAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior sftpAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	account, err := r.p.API.GetSftpAccount(ctx, prior.Env.ValueString(), prior.ID.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read SFTP account", featureSFTP, err)
		return
	}
	state, d := sftpAccountFrom(ctx, account, prior)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *sftpAccountResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state sftpAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	env, id := state.Env.ValueString(), state.ID.ValueString()

	var (
		body    hyperfluid.PatchSftpAccountRequest
		changed bool
	)
	if !plan.Bucket.Equal(state.Bucket) {
		body.Bucket, changed = nullable(stringPtr(plan.Bucket)), true
	}
	if !plan.Prefix.Equal(state.Prefix) {
		body.Prefix, changed = nullable(stringPtr(plan.Prefix)), true
	}
	if !plan.Access.Equal(state.Access) {
		access := hyperfluid.SftpAccess(plan.Access.ValueString())
		body.Access, changed = hyperfluid.NewNullable(access), true
	}
	if !plan.AllowedSourceCidrs.Equal(state.AllowedSourceCidrs) {
		changed = true
		if plan.AllowedSourceCidrs.IsNull() {
			// Any source may connect again.
			body.AllowedSourceCidrs = hyperfluid.ExplicitNull[[]string]()
		} else {
			cidrs, d := setToStringSlice(ctx, plan.AllowedSourceCidrs)
			resp.Diagnostics.Append(d...)
			if cidrs == nil {
				cidrs = []string{}
			}
			body.AllowedSourceCidrs = hyperfluid.NewNullable(cidrs)
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if changed {
		if err := r.p.API.PatchSftpAccount(ctx, env, id, body); err != nil {
			addGatedError(&resp.Diagnostics, "Failed to update SFTP account", featureSFTP, err)
			return
		}
	}

	if !plan.AuthorizedKeys.Equal(state.AuthorizedKeys) {
		keys, d := sftpKeysFrom(ctx, plan.AuthorizedKeys)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		if err := r.reconcileKeys(ctx, env, id, keys); err != nil {
			addGatedError(&resp.Diagnostics, "Failed to update the SFTP account's keys", featureSFTP, err)
			return
		}
	}

	account, err := r.p.API.GetSftpAccount(ctx, env, id)
	if err != nil {
		addGatedError(&resp.Diagnostics, "Failed to read SFTP account after update", featureSFTP, err)
		return
	}
	newState, d := sftpAccountFrom(ctx, account, plan)
	resp.Diagnostics.Append(d...)
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// reconcileKeys makes the account's keys the declared set. New keys are added
// before any is revoked, so the login never loses every key it should keep; a
// key whose label changed is revoked and added again, the API having no edit.
func (r *sftpAccountResource) reconcileKeys(ctx context.Context, env, id string, want []sftpKeyModel) error {
	account, err := r.p.API.GetSftpAccount(ctx, env, id)
	if err != nil {
		return err
	}
	have := map[string]hyperfluid.SftpKeyView{}
	for _, k := range account.AuthorizedKeys {
		have[sftpKeyBody(k.PublicKey)] = k
	}
	add := func(k sftpKeyModel) error {
		return r.p.API.AddSftpKey(ctx, env, id, hyperfluid.SftpKeyInput{PublicKey: k.PublicKey.ValueString(), Label: stringPtr(k.Label)})
	}
	keep := map[string]bool{}
	var relabel []sftpKeyModel
	for _, k := range want {
		body := sftpKeyBody(k.PublicKey.ValueString())
		keep[body] = true
		existing, ok := have[body]
		switch {
		case !ok:
			if err := add(k); err != nil {
				return err
			}
		case !k.Label.IsNull() && (existing.Label == nil || *existing.Label != k.Label.ValueString()):
			relabel = append(relabel, k)
		}
	}
	for body, k := range have {
		if !keep[body] {
			if err := r.p.API.DeleteSftpKey(ctx, env, id, k.ID.String()); err != nil {
				return err
			}
		}
	}
	for _, k := range relabel {
		if err := r.p.API.DeleteSftpKey(ctx, env, id, have[sftpKeyBody(k.PublicKey.ValueString())].ID.String()); err != nil {
			return err
		}
		if err := add(k); err != nil {
			return err
		}
	}
	return nil
}

func (r *sftpAccountResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state sftpAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.p.API.DeleteSftpAccount(ctx, state.Env.ValueString(), state.ID.ValueString()); err != nil {
		addGatedError(&resp.Diagnostics, "Failed to delete SFTP account", featureSFTP, err)
	}
}

// ImportState takes `<env id>/<account id>`.
func (r *sftpAccountResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	env, id, err := splitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import id", "expected `<environment id>/<account id>`: "+err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("env"), env)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

func sftpKeysFrom(ctx context.Context, set types.Set) ([]sftpKeyModel, diag.Diagnostics) {
	var keys []sftpKeyModel
	if set.IsNull() || set.IsUnknown() {
		return nil, nil
	}
	d := set.ElementsAs(ctx, &keys, false)
	return keys, d
}

// sftpKeyBody is what identifies a public key: its type and its base64 body,
// without the comment, which the platform does not keep with the key.
func sftpKeyBody(publicKey string) string {
	fields := strings.Fields(publicKey)
	if len(fields) > 2 {
		fields = fields[:2]
	}
	return strings.Join(fields, " ")
}

// sftpAccountFrom maps an account, keeping from prior how the configuration
// wrote what the platform stores in another form: a key's text and an unset
// label (which reads back as the key's comment), and source ranges the platform
// normalizes.
func sftpAccountFrom(ctx context.Context, a *hyperfluid.SftpAccountView, prior sftpAccountModel) (sftpAccountModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	priorKeys, d := sftpKeysFrom(ctx, prior.AuthorizedKeys)
	diags.Append(d...)
	configured := map[string]sftpKeyModel{}
	for _, k := range priorKeys {
		configured[sftpKeyBody(k.PublicKey.ValueString())] = k
	}
	keys := make([]sftpKeyModel, 0, len(a.AuthorizedKeys))
	for _, k := range a.AuthorizedKeys {
		m := sftpKeyModel{PublicKey: types.StringValue(k.PublicKey), Label: optString(k.Label)}
		if c, ok := configured[sftpKeyBody(k.PublicKey)]; ok {
			m.PublicKey = c.PublicKey
			if c.Label.IsNull() {
				m.Label = c.Label
			}
		}
		keys = append(keys, m)
	}
	keySet, d := types.SetValueFrom(ctx, sftpKeyType, keys)
	diags.Append(d...)

	cidrs := types.SetNull(types.StringType)
	if a.AllowedSourceCidrs != nil {
		cidrs, d = types.SetValueFrom(ctx, types.StringType, a.AllowedSourceCidrs)
		diags.Append(d...)
		var priorCidrs []string
		if !prior.AllowedSourceCidrs.IsNull() && !prior.AllowedSourceCidrs.IsUnknown() {
			diags.Append(prior.AllowedSourceCidrs.ElementsAs(ctx, &priorCidrs, false)...)
			if sameSourceRanges(priorCidrs, a.AllowedSourceCidrs) {
				cidrs = prior.AllowedSourceCidrs
			}
		}
	}
	return sftpAccountModel{
		ID:                             types.StringValue(a.ID.String()),
		Env:                            types.StringValue(a.HarborID.String()),
		Login:                          types.StringValue(a.Login),
		Bucket:                         types.StringValue(a.Bucket),
		Prefix:                         types.StringValue(a.Prefix),
		Access:                         types.StringValue(string(a.Access)),
		AllowedSourceCidrs:             cidrs,
		AuthorizedKeys:                 keySet,
		ServiceAccountID:               types.StringValue(a.ServiceAccountID.String()),
		SourceRestrictionUnenforceable: types.BoolValue(a.SourceRestrictionUnenforceable),
	}, diags
}

// sameSourceRanges reports whether two lists name the same networks, whatever
// their order, duplicates or host bits (`10.0.0.7/24` is `10.0.0.0/24`).
func sameSourceRanges(a, b []string) bool {
	normalize := func(in []string) ([]string, bool) {
		seen := map[string]bool{}
		for _, s := range in {
			s = strings.TrimSpace(s)
			if !strings.Contains(s, "/") {
				addr, err := netip.ParseAddr(s)
				if err != nil {
					return nil, false
				}
				s = netip.PrefixFrom(addr, addr.BitLen()).String()
			}
			p, err := netip.ParsePrefix(s)
			if err != nil {
				return nil, false
			}
			seen[p.Masked().String()] = true
		}
		out := make([]string, 0, len(seen))
		for s := range seen {
			out = append(out, s)
		}
		sort.Strings(out)
		return out, true
	}
	na, ok := normalize(a)
	if !ok {
		return false
	}
	nb, ok := normalize(b)
	if !ok || len(na) != len(nb) {
		return false
	}
	for i := range na {
		if na[i] != nb[i] {
			return false
		}
	}
	return true
}
