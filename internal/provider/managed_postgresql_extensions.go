// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
)

// managed_postgresql_extensions.go — the `extensions` set of a managed
// PostgreSQL (ADR-0054 in the monorepo). The platform owns a catalog of
// extensions; a tenant declares names from it, and the operator installs them
// through CloudNativePG. The console validates the names, and the operator
// checks them again, so this file only shapes the request and reads it back.
//
// Two rules from the platform shape the attribute:
//   - The declared list is replaced as a whole, and an extension left out of
//     it stays installed (reported `unmanaged`). Dropping one is an explicit
//     `ensure = "absent"` entry, because DROP EXTENSION takes its types,
//     columns and indexes with it.
//   - A null `extensions` means Terraform does not manage the list at all, so
//     a database whose extensions are managed elsewhere (the console, hfctl) is
//     never rewritten by an apply that does not mention them.

// extensionModel is one declared extension.
type extensionModel struct {
	Name    types.String `tfsdk:"name"`
	Ensure  types.String `tfsdk:"ensure"`
	Version types.String `tfsdk:"version"`
}

func extensionObjectType() basetypes.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":    types.StringType,
		"ensure":  types.StringType,
		"version": types.StringType,
	}}
}

// extensionStatusModel is one extension as the operator last observed it.
type extensionStatusModel struct {
	Name             types.String `tfsdk:"name"`
	Phase            types.String `tfsdk:"phase"`
	InstalledVersion types.String `tfsdk:"installed_version"`
	AvailableVersion types.String `tfsdk:"available_version"`
	Message          types.String `tfsdk:"message"`
}

func extensionStatusObjectType() basetypes.ObjectType {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":              types.StringType,
		"phase":             types.StringType,
		"installed_version": types.StringType,
		"available_version": types.StringType,
		"message":           types.StringType,
	}}
}

func extensionsSchema() schema.SetNestedAttribute {
	return schema.SetNestedAttribute{
		Optional: true,
		MarkdownDescription: "PostgreSQL extensions to enable. Removing an entry does not uninstall the " +
			"extension: set `ensure = \"absent\"` to drop it. Enabling `pg_stat_statements` or `pgaudit` " +
			"restarts the cluster.",
		Validators: []validator.Set{uniqueExtensionNames{}},
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name": schema.StringAttribute{
					Required:            true,
					MarkdownDescription: "Extension name, e.g. `postgis`, `postgres_fdw`, `vector`.",
					Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				},
				"ensure": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "`present` (default) or `absent`.",
					Validators: []validator.String{stringvalidator.OneOf(
						string(hyperfluid.ExtensionEnsurePresent), string(hyperfluid.ExtensionEnsureAbsent))},
				},
				"version": schema.StringAttribute{
					Optional:            true,
					MarkdownDescription: "Version to install. Defaults to the version available on the cluster.",
					Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				},
			},
		},
	}
}

func extensionStatusSchema() schema.ListNestedAttribute {
	str := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	return schema.ListNestedAttribute{
		Computed:            true,
		MarkdownDescription: "State of the extensions installed on the cluster.",
		NestedObject: schema.NestedAttributeObject{
			Attributes: map[string]schema.Attribute{
				"name":              str("Extension name."),
				"phase":             str("`installing`, `installed`, `failed`, `absent` or `unmanaged`."),
				"installed_version": str("Installed version."),
				"available_version": str("Default version available on the cluster."),
				"message":           str("Error message, when `failed`."),
			},
		},
	}
}

// uniqueExtensionNames refuses two entries for the same extension: the
// platform keeps one declaration per name, so the second would silently win.
type uniqueExtensionNames struct{}

func (uniqueExtensionNames) Description(context.Context) string {
	return "each extension name appears once"
}

func (v uniqueExtensionNames) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uniqueExtensionNames) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var entries []extensionModel
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &entries, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Name.IsNull() || e.Name.IsUnknown() {
			continue
		}
		name := e.Name.ValueString()
		if seen[name] {
			resp.Diagnostics.AddAttributeError(req.Path, "Duplicate extension",
				fmt.Sprintf("extension %q is declared more than once", name))
			return
		}
		seen[name] = true
	}
}

// extensionRequestsFrom turns the configured set into the API's declared list,
// sorted by name so the request is stable. ok is false when the set is null or
// unknown: Terraform does not manage the list.
func extensionRequestsFrom(ctx context.Context, set types.Set) (items []hyperfluid.ExtensionRequestItem, ok bool, d diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, false, d
	}
	var entries []extensionModel
	d.Append(set.ElementsAs(ctx, &entries, false)...)
	if d.HasError() {
		return nil, false, d
	}
	items = make([]hyperfluid.ExtensionRequestItem, 0, len(entries))
	for _, e := range entries {
		item := hyperfluid.ExtensionRequestItem{Name: e.Name.ValueString()}
		if !e.Ensure.IsNull() && !e.Ensure.IsUnknown() {
			ensure := hyperfluid.ExtensionEnsure(e.Ensure.ValueString())
			item.Ensure = &ensure
		}
		if !e.Version.IsNull() && !e.Version.IsUnknown() {
			item.Version = e.Version.ValueStringPointer()
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, true, d
}

// createExtensionNames returns the names the create request can carry, or
// ok=false when the list says more than names: the create body only enables
// extensions at the image's version, so a pinned version or an `absent` entry
// is applied with a follow-up PUT instead.
func createExtensionNames(items []hyperfluid.ExtensionRequestItem) (names []string, ok bool) {
	names = make([]string, 0, len(items))
	for _, i := range items {
		if i.Version != nil || (i.Ensure != nil && *i.Ensure != hyperfluid.ExtensionEnsurePresent) {
			return nil, false
		}
		names = append(names, i.Name)
	}
	return names, true
}

// extensionsFromDeclared reads the declared list back into the attribute.
// prior is the value the read replaces: a null prior stays null (the list is
// not managed here), and an `ensure` the configuration left out stays null
// although the platform reports it as `present`.
func extensionsFromDeclared(ctx context.Context, resp *hyperfluid.ManagedPostgresqlExtensionsResponse, prior types.Set) (types.Set, diag.Diagnostics) {
	var d diag.Diagnostics
	if prior.IsNull() || prior.IsUnknown() || resp == nil {
		return prior, d
	}
	var priorEntries []extensionModel
	d.Append(prior.ElementsAs(ctx, &priorEntries, false)...)
	if d.HasError() {
		return prior, d
	}
	priorByName := make(map[string]extensionModel, len(priorEntries))
	for _, e := range priorEntries {
		priorByName[e.Name.ValueString()] = e
	}

	out := []extensionModel{}
	for _, item := range resp.Extensions {
		if item.Declared == nil {
			continue
		}
		ensure := types.StringValue(string(item.Declared.Ensure))
		if p, had := priorByName[item.Name]; item.Declared.Ensure == hyperfluid.ExtensionEnsurePresent && (!had || p.Ensure.IsNull()) {
			ensure = types.StringNull()
		}
		out = append(out, extensionModel{
			Name:    types.StringValue(item.Name),
			Ensure:  ensure,
			Version: optString(item.Declared.Version),
		})
	}
	set, dd := types.SetValueFrom(ctx, extensionObjectType(), out)
	d.Append(dd...)
	return set, d
}

// extensionStatusFrom lists every extension the operator reports, catalog
// order first and then anything outside the catalog.
func extensionStatusFrom(ctx context.Context, resp *hyperfluid.ManagedPostgresqlExtensionsResponse) (types.List, diag.Diagnostics) {
	if resp == nil {
		return types.ListNull(extensionStatusObjectType()), nil
	}
	out := []extensionStatusModel{}
	add := func(s hyperfluid.ExtensionStatus) {
		out = append(out, extensionStatusModel{
			Name:             types.StringValue(s.Name),
			Phase:            types.StringValue(string(s.Phase)),
			InstalledVersion: optString(s.InstalledVersion),
			AvailableVersion: optString(s.AvailableVersion),
			Message:          optString(s.Message),
		})
	}
	for _, item := range resp.Extensions {
		if item.Status != nil {
			add(*item.Status)
		}
	}
	for _, s := range resp.Uncatalogued {
		add(s)
	}
	return types.ListValueFrom(ctx, extensionStatusObjectType(), out)
}

// extensionsSettled reports whether every declared extension reached the
// phase it asks for, or the error of the ones that failed.
func extensionsSettled(resp *hyperfluid.ManagedPostgresqlExtensionsResponse, want []hyperfluid.ExtensionRequestItem) (bool, error) {
	observed := map[string]hyperfluid.ExtensionStatus{}
	for _, item := range resp.Extensions {
		if item.Status != nil {
			observed[item.Name] = *item.Status
		}
	}
	for _, s := range resp.Uncatalogued {
		observed[s.Name] = s
	}

	var failures []string
	settled := true
	for _, w := range want {
		target := hyperfluid.ExtensionPhaseInstalled
		if w.Ensure != nil && *w.Ensure == hyperfluid.ExtensionEnsureAbsent {
			target = hyperfluid.ExtensionPhaseAbsent
		}
		s, seen := observed[w.Name]
		switch {
		case !seen:
			settled = false
		case s.Phase == hyperfluid.ExtensionPhaseFailed:
			msg := "failed"
			if s.Message != nil && *s.Message != "" {
				msg = *s.Message
			}
			failures = append(failures, fmt.Sprintf("%s: %s", w.Name, msg))
		case s.Phase != target:
			settled = false
		}
	}
	if len(failures) > 0 {
		return false, errors.New(strings.Join(failures, "; "))
	}
	return settled, nil
}

// waitExtensions polls until every declared extension is installed (or
// absent, as asked), and fails as soon as one is reported failed.
func (r *managedPostgresqlResource) waitExtensions(ctx context.Context, id string, want []hyperfluid.ExtensionRequestItem) error {
	if len(want) == 0 {
		return nil
	}
	_, err := waitForReady(ctx, managedPostgresqlWaitTimeout, func() (*hyperfluid.ManagedPostgresqlExtensionsResponse, bool, error) {
		resp, err := r.p.API.GetManagedPostgresqlExtensions(ctx, r.p.OrgID, id)
		if err != nil {
			return nil, false, err
		}
		ok, err := extensionsSettled(resp, want)
		return resp, ok, err
	})
	return err
}

// readExtensions fetches the extensions view. A console that predates the
// endpoint answers 404 for a cluster the caller just read: that is "no
// extensions to report" unless the configuration manages them.
func (r *managedPostgresqlResource) readExtensions(ctx context.Context, id string, managed bool) (*hyperfluid.ManagedPostgresqlExtensionsResponse, error) {
	resp, err := r.p.API.GetManagedPostgresqlExtensions(ctx, r.p.OrgID, id)
	if errors.Is(err, client.ErrNotFound) {
		if managed {
			return nil, errors.New("extensions are not supported by this Hyperfluid version")
		}
		return nil, nil
	}
	return resp, err
}
