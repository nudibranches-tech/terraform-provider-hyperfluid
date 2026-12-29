// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
)

// container_app_resource.go — the CaaS resource. Updates carry the spec's
// resource_version for optimistic concurrency. resource_tier is kept from prior
// state: the /crd GET infers a tier from the size sold, which a custom size can
// match too.

var (
	_ resource.Resource                     = &containerAppResource{}
	_ resource.ResourceWithValidateConfig   = &containerAppResource{}
	_ resource.ResourceWithModifyPlan       = &containerAppResource{}
	_ resource.ResourceWithConfigValidators = &containerAppResource{}
	_ resource.ResourceWithConfigure        = &containerAppResource{}
	_ resource.ResourceWithImportState      = &containerAppResource{}
)

// maxPortEntries matches the CRD's cap.
const maxPortEntries = 16

const containerAppWaitTimeout = 5 * time.Minute

func NewContainerAppResource() resource.Resource {
	return &containerAppResource{}
}

type containerAppResource struct {
	p *providerData
}

type containerAppModel struct {
	ID               types.String `tfsdk:"id"`
	Env              types.String `tfsdk:"env"`
	Name             types.String `tfsdk:"name"`
	Slug             types.String `tfsdk:"slug"`
	DisplayName      types.String `tfsdk:"display_name"`
	Description      types.String `tfsdk:"description"`
	Tags             types.List   `tfsdk:"tags"`
	ImageRepository  types.String `tfsdk:"image_repository"`
	ImageTag         types.String `tfsdk:"image_tag"`
	Port             types.Int64  `tfsdk:"port"`
	Replicas         types.Int64  `tfsdk:"replicas"`
	Enabled          types.Bool   `tfsdk:"enabled"`
	ExposeToInternet types.Bool   `tfsdk:"expose_to_internet"`
	PortForward      types.Bool   `tfsdk:"port_forward"`
	VolumeBackup     types.Object `tfsdk:"volume_backup"`
	ResourceTier     types.String `tfsdk:"resource_tier"`
	HealthCheckPath  types.String `tfsdk:"health_check_path"`
	HealthCheckPort  types.Int64  `tfsdk:"health_check_port"`

	// computed
	ResourceVersion   types.String `tfsdk:"resource_version"`
	CPURequest        types.String `tfsdk:"cpu_request"`
	CPULimit          types.String `tfsdk:"cpu_limit"`
	MemoryRequest     types.String `tfsdk:"memory_request"`
	MemoryLimit       types.String `tfsdk:"memory_limit"`
	Phase             types.String `tfsdk:"phase"`
	Endpoint          types.String `tfsdk:"endpoint"`
	DesiredReplicas   types.Int64  `tfsdk:"desired_replicas"`
	AvailableReplicas types.Int64  `tfsdk:"available_replicas"`

	PortForwardAllowed types.Bool `tfsdk:"port_forward_allowed"`

	// A framework type, not a Go slice: `ports` is Optional+Computed, so it is
	// unknown in the plan whenever the config leaves it out, and only these types
	// can carry an unknown value.
	Ports types.List `tfsdk:"ports"`

	// ImageSource is the `image_source` block, null when the image is literal.
	ImageSource   types.Object `tfsdk:"image_source"`
	ResolvedImage types.String `tfsdk:"resolved_image"`
	ResolvedRef   types.String `tfsdk:"resolved_ref"`
	Revision      types.String `tfsdk:"revision"`
	LastSyncedAt  types.String `tfsdk:"last_synced_at"`
	SyncError     types.String `tfsdk:"sync_error"`

	// The workload lists (container_app_workload.go).
	EnvVars          types.List `tfsdk:"env_vars"`
	ImagePullSecrets types.List `tfsdk:"image_pull_secrets"`
	Command          types.List `tfsdk:"command"`
	Args             types.List `tfsdk:"args"`
	InitContainers   types.List `tfsdk:"init_containers"`
	FileMounts       types.List `tfsdk:"file_mounts"`

	// Sizing, scaling, domains and metrics (container_app_scaling.go).
	CustomResources      types.Object `tfsdk:"custom_resources"`
	ResourceMode         types.String `tfsdk:"resource_mode"`
	Autoscaling          types.Object `tfsdk:"autoscaling"`
	Metrics              types.Object `tfsdk:"metrics"`
	CustomDomains        types.List   `tfsdk:"custom_domains"`
	CustomDomainStatuses types.List   `tfsdk:"custom_domain_statuses"`
	ImageDigest          types.String `tfsdk:"image_digest"`
	TagIsFloating        types.Bool   `tfsdk:"tag_is_floating"`
}

// containerAppPortModel is one published port.
type containerAppPortModel struct {
	Name     types.String `tfsdk:"name"`
	Port     types.Int64  `tfsdk:"port"`
	Protocol types.String `tfsdk:"protocol"`
	Primary  types.Bool   `tfsdk:"primary"`
}

func containerAppPortType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"name":     types.StringType,
		"port":     types.Int64Type,
		"protocol": types.StringType,
		"primary":  types.BoolType,
	}}
}

// portProtocols are the platform's port kinds, as the console offers them: one
// choice that carries both the L4 protocol and, for HTTP, the L7 one the
// ingress needs. Only HTTP is publishable — raw TCP/UDP is reachable in-cluster
// through the app's Service.
var portProtocols = []string{"HTTP", "TCP", "UDP"}

// wireProtocols maps a port kind onto the (L4, L7) pair the API takes.
var wireProtocols = map[string]struct {
	protocol    hyperfluid.PortProtocol
	appProtocol *hyperfluid.AppProtocol
}{
	"HTTP": {protocol: hyperfluid.PortProtocolTCP, appProtocol: ptr(hyperfluid.AppProtocolHTTP)},
	"TCP":  {protocol: hyperfluid.PortProtocolTCP},
	"UDP":  {protocol: hyperfluid.PortProtocolUDP},
}

func ptr[T any](v T) *T { return &v }

// portProtocolOf collapses the API's pair back into the single kind.
func portProtocolOf(protocol hyperfluid.PortProtocol, appProtocol *hyperfluid.AppProtocol) string {
	if appProtocol != nil && *appProtocol == hyperfluid.AppProtocolHTTP {
		return "HTTP"
	}
	if protocol == hyperfluid.PortProtocolUDP {
		return "UDP"
	}
	return "TCP"
}

func (r *containerAppResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_container_app"
}

func (r *containerAppResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A container app: a container image run as a service in an environment. Settings " +
			"you leave out keep whatever the app already has; removing one that Terraform set clears it.\n\n" +
			"To deploy from Git, set an `image_source` block instead of `image_repository` and `image_tag`.\n\n" +
			"~> Overriding `command` or `args`, on the app or an init container, needs the organization's container " +
			"command override feature; without it the apply is refused.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"env": schema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Environment id the app runs in. Changing this forces a new app.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"name": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "The app's slug, under its former name. Use `slug` instead. Changing this forces a new app.",
				DeprecationMessage:  "Use slug instead. Renaming name to slug in the configuration plans no change.",
				Validators:          []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("slug"))},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"slug": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Identifier of the app, unique in its environment: lowercase letters, digits and " +
					"single hyphens, at most 49 characters. Defaults to one derived from `display_name`. Changing this forces a new app.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 49),
					stringvalidator.RegexMatches(regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`),
						"must be lowercase letters, digits and single hyphens, not starting or ending with a hyphen"),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					stringplanmodifier.RequiresReplace(),
				},
			},
			"display_name": schema.StringAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Name shown in the console, at most 255 characters. Defaults to the slug.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 255),
					stringvalidator.RegexMatches(untrimmed, "must not start or end with whitespace"),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"description": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Free-form description, at most 1000 characters.",
				Validators:          []validator.String{stringvalidator.LengthAtMost(1000)},
			},
			"tags": schema.ListAttribute{
				ElementType: types.StringType, Optional: true, Computed: true,
				MarkdownDescription: "Tags, at most 20 of at most 64 characters each.",
				Validators: []validator.List{
					listvalidator.SizeAtMost(20),
					listvalidator.ValueStringsAre(
						stringvalidator.LengthBetween(1, 64),
						stringvalidator.RegexMatches(untrimmed, "must not start or end with whitespace"),
					),
				},
			},
			"image_repository": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Image repository. Required unless `image_source` is set.",
			},
			"image_tag": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Image tag. Required unless `image_source` is set.",
			},
			"port": schema.Int64Attribute{
				Optional: true, Computed: true,
				MarkdownDescription: "**Deprecated — use `ports`.** Single container port; conflicts with `ports` and is " +
					"ignored once the app has them. Reads as the primary port, null for an app with `ports = []`.",
				PlanModifiers: []planmodifier.Int64{primaryPortFollowsPorts{}},
			},
			"replicas": schema.Int64Attribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Number of replicas, at most 5. Conflicts with `autoscaling`.",
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"enabled": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Whether the app is running. Defaults to true.",
				Default:             booldefault.StaticBool(true),
			},
			"expose_to_internet": schema.BoolAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Whether the app gets public routes (its platform host and custom domains), served by its primary " +
					"`HTTP` port. Defaults to false: reachable in-cluster only. An app with `ports = []` cannot be exposed.",
				Default: booldefault.StaticBool(false),
			},
			"port_forward": portForwardAttribute("its TCP ports", "container_app:port_forward",
				"the `container_apps_port_forward` security rule"),
			"port_forward_allowed": portForwardAllowedAttribute(),
			"volume_backup":        volumeBackupAttribute("the app's volumes are"),
			"resource_tier": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Size of each replica: `nano`, `micro`, `small`, `medium`, `large` or `xlarge`. Conflicts with `custom_resources`.",
				Validators: []validator.String{
					stringvalidator.OneOf("nano", "micro", "small", "medium", "large", "xlarge"),
				},
			},
			"health_check_path": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "HTTP path probed for health, on `health_check_port` or else the primary port. An app " +
					"that listens on no port (`ports = []`, or a new app with neither `ports` nor `port`) has no primary " +
					"port, so it needs `health_check_port`.",
			},
			"health_check_port": schema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Port probed for health. Requires `health_check_path`.",
				Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("health_check_path"))},
			},

			"resource_version":   computedString("Version of the app's spec, used to detect concurrent edits."),
			"cpu_request":        computedString("CPU request of each replica."),
			"cpu_limit":          computedString("CPU limit of each replica."),
			"memory_request":     computedString("Memory request of each replica."),
			"memory_limit":       computedString("Memory limit of each replica."),
			"phase":              computedString("Current lifecycle phase."),
			"endpoint":           computedString("Public URL, once the app is exposed."),
			"desired_replicas":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Replicas the platform is aiming for."},
			"available_replicas": schema.Int64Attribute{Computed: true, MarkdownDescription: "Replicas currently available."},
			"ports": schema.ListNestedAttribute{
				Optional: true, Computed: true,
				MarkdownDescription: "Ports the container listens on, at most 16. Only the `primary` port gets a public route. " +
					"`[]` declares an app that listens on no port: no other application or internet visitor can reach it, it " +
					"gets no default health probe, and it cannot be the target of a `hyperfluid_service_link`. Left out, a new " +
					"app listens on the deprecated `port` if set, else on no port, and an existing app keeps its ports.",
				Validators: []validator.List{
					listvalidator.ConflictsWith(path.MatchRoot("port")),
					listvalidator.SizeAtMost(maxPortEntries),
				},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name": schema.StringAttribute{
							Required: true,
							MarkdownDescription: "Port name, unique in the app, such as `http`: at most 15 lowercase letters, " +
								"digits and single hyphens, with at least one letter.",
							Validators: []validator.String{
								stringvalidator.LengthBetween(1, 15),
								// Kubernetes validates this as an IANA_SVC_NAME, stricter than a
								// DNS-1123 label. Split in two because RE2 has no lookahead.
								stringvalidator.RegexMatches(
									regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`),
									"must be lowercase letters, digits and hyphens, with no leading, trailing or consecutive hyphens",
								),
								stringvalidator.RegexMatches(
									regexp.MustCompile(`[a-z]`),
									"must contain at least one letter",
								),
							},
						},
						"port": schema.Int64Attribute{
							Required:            true,
							MarkdownDescription: "Port the container listens on.",
							Validators:          []validator.Int64{int64validator.Between(1, 65535)},
						},
						"protocol": schema.StringAttribute{
							Optional: true, Computed: true,
							Default:             stringdefault.StaticString("HTTP"),
							MarkdownDescription: "`HTTP`, `TCP` or `UDP`. Defaults to `HTTP`; `TCP` and `UDP` ports are reachable in-cluster only.",
							Validators:          []validator.String{stringvalidator.OneOf(portProtocols...)},
						},
						"primary": schema.BoolAttribute{
							Optional: true, Computed: true,
							MarkdownDescription: "Whether public routes and the health probe use this port. Only one `HTTP` " +
								"port can be primary; a lone `HTTP` port is primary by default.",
						},
					},
				},
			},
		},
		Blocks: map[string]schema.Block{
			"image_source": imageSourceBlock(),
		},
	}
	for name, a := range gitStatusAttributes() {
		resp.Schema.Attributes[name] = a
	}
	for name, a := range workloadAttributes() {
		resp.Schema.Attributes[name] = a
	}
	for name, a := range scalingAttributes() {
		resp.Schema.Attributes[name] = a
	}
}

// untrimmed matches a value with no leading or trailing whitespace: the API
// trims it, so a padded value would come back different from the config.
var untrimmed = regexp.MustCompile(`^\S(.*\S)?$`)

func (r *containerAppResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.AtLeastOneOf(path.MatchRoot("slug"), path.MatchRoot("name"), path.MatchRoot("display_name")),
	}
}

func (r *containerAppResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// validateImage requires a literal image unless a Git source supplies it. The
// two together are refused by the schema (image_source conflicts with both
// image attributes); the half-set literal image is what it cannot express.
func validateImage(cfg containerAppModel, diags *diag.Diagnostics) {
	if !cfg.ImageSource.IsNull() {
		// A nested block cannot be marked required: the framework would demand it
		// of an absent parent too.
		git, ok := cfg.ImageSource.Attributes()["git"].(types.Object)
		if !ok || git.IsNull() {
			diags.AddAttributeError(path.Root("image_source").AtName("git"), "Missing git block",
				"image_source needs a git block naming the repository that declares the image.")
			return
		}
		for _, name := range []string{"provider", "repository", "credential"} {
			if v, ok := git.Attributes()[name].(types.String); ok && v.IsNull() {
				detail := "The git block requires " + name + "."
				if name == "credential" {
					detail = "The git block requires credential, the name of an scm_credential hyperfluid_secret, " +
						"even for a public repository: every Git source reads its repository with a token."
				}
				diags.AddAttributeError(path.Root("image_source").AtName("git").AtName(name), "Missing "+name, detail)
			}
		}
		return
	}
	if cfg.ImageRepository.IsNull() {
		diags.AddAttributeError(path.Root("image_repository"), "Missing image",
			"image_repository is required unless an image_source block supplies the image.")
	}
	if cfg.ImageTag.IsNull() {
		diags.AddAttributeError(path.Root("image_tag"), "Missing image",
			"image_tag is required unless an image_source block supplies the image.")
	}
}

// ValidateConfig applies the platform's port rules at plan time. The API checks
// most of them too, but the exposure rule it does not: it accepts
// expose_to_internet on an app with no HTTP port and simply wires no routes, so
// the app ends up unreachable with nothing to say why.
func (r *containerAppResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg containerAppModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	validateImage(cfg, &resp.Diagnostics)
	validateWorkload(ctx, cfg, &resp.Diagnostics)
	validateScaling(ctx, cfg, &resp.Diagnostics)
	if cfg.Ports.IsNull() || cfg.Ports.IsUnknown() {
		return
	}
	var ports []containerAppPortModel
	resp.Diagnostics.Append(cfg.Ports.ElementsAs(ctx, &ports, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	httpPorts, primaries := 0, 0
	for i, p := range ports {
		isHTTP := p.Protocol.ValueString() == "HTTP" || p.Protocol.IsNull()
		if isHTTP {
			httpPorts++
		}
		if p.Primary.ValueBool() {
			primaries++
			if !isHTTP {
				resp.Diagnostics.AddAttributeError(
					path.Root("ports").AtListIndex(i).AtName("primary"),
					"Only an HTTP port can be primary",
					"Raw TCP and UDP cannot be published: the platform ingress terminates HTTP(S) and has no "+
						"listener for anything else. Set protocol to HTTP, or drop primary.",
				)
			}
		}
	}

	if primaries > 1 {
		resp.Diagnostics.AddAttributeError(path.Root("ports"), "At most one port may be primary",
			fmt.Sprintf("%d ports are marked primary. Exactly one carries the public routes and the default health probe.", primaries))
	}
	if len(ports) > 1 && httpPorts > 0 && primaries == 0 {
		resp.Diagnostics.AddAttributeError(path.Root("ports"), "One port must be primary",
			"An app declaring several ports must mark exactly one HTTP port primary, so the platform knows which one its routes and health probe target.")
	}
	if cfg.ExposeToInternet.ValueBool() && httpPorts == 0 {
		detail := "The app publishes no HTTP port, so there is nothing the platform ingress can route to and the app would stay unreachable. " +
			"Give a port protocol HTTP, or leave expose_to_internet off — raw TCP and UDP ports are reachable in-cluster through the app's Service."
		if len(ports) == 0 {
			detail = "ports = [] declares an app that listens on no port, so there is nothing the platform ingress can route to. " +
				"Declare an HTTP port, or leave expose_to_internet off."
		}
		resp.Diagnostics.AddAttributeError(path.Root("expose_to_internet"), "Nothing to expose", detail)
	}
	if len(ports) == 0 {
		refuseHealthCheckWithoutPort(cfg, "ports = []", &resp.Diagnostics)
	}
}

// ModifyPlan refuses on a new app what the platform refuses on create: declared
// with neither `ports` nor `port`, it listens on no port.
func (r *containerAppResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	keepStateWhenUnchanged(req, resp)
	if !req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var cfg containerAppModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || !cfg.Ports.IsNull() || !cfg.Port.IsNull() {
		return
	}
	refuseHealthCheckWithoutPort(cfg, "a new app with neither ports nor port", &resp.Diagnostics)
}

// refuseHealthCheckWithoutPort reports a health check on an app that listens on
// no port: the platform probes the primary port by default, there is none, and
// the console refuses the request.
func refuseHealthCheckWithoutPort(cfg containerAppModel, why string, diags *diag.Diagnostics) {
	if cfg.HealthCheckPath.IsNull() || cfg.HealthCheckPath.IsUnknown() || !cfg.HealthCheckPort.IsNull() {
		return
	}
	diags.AddAttributeError(path.Root("health_check_path"), "Nothing to health-check",
		why+" listens on no port, so the platform has no port to probe. "+
			"Set health_check_port to the port the health endpoint listens on, or remove health_check_path.")
}

func (r *containerAppResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, cfg containerAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ports, d := portInputs(ctx, cfg.Ports)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	src, d := gitSourceFromObject(ctx, plan.ImageSource)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	tags, d := listToStringSlice(ctx, plan.Tags)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	workload, d := workloadInputsFor(ctx, plan, nil)
	resp.Diagnostics.Append(d...)
	scaling, d := scalingInputsFor(ctx, plan, nil)
	resp.Diagnostics.Append(d...)
	volumeBackup, d := volumeBackupInput(ctx, plan.VolumeBackup)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The config, not the plan: slug, name and display_name are Optional+Computed,
	// so they are unknown in the plan whenever the config leaves them out.
	slug := cfg.Slug
	if slug.IsNull() {
		slug = cfg.Name
	}
	displayName := cfg.DisplayName
	if displayName.IsNull() {
		displayName = slug
	}

	env := plan.Env.ValueString()
	body := hyperfluid.CreateContainerAppCrdRequestBody{
		Name:             displayName.ValueString(),
		Slug:             stringPtr(slug),
		Description:      stringPtr(plan.Description),
		ImageRepository:  stringPtr(plan.ImageRepository),
		ImageTag:         stringPtr(plan.ImageTag),
		Enabled:          enabledOrDefault(plan.Enabled),
		ExposeToInternet: boolPtr(plan.ExposeToInternet),
		PortForward:      portForwardCreate(plan.PortForward),
		VolumeBackup:     volumeBackup,
		Port:             int32PtrFromInt64(plan.Port),
		Replicas:         int32PtrFromInt64(plan.Replicas),
		HealthCheckPath:  stringPtr(plan.HealthCheckPath),
		HealthCheckPort:  int32PtrFromInt64(plan.HealthCheckPort),
		Env:              listValue(workload.Env),
		SecretRefs:       listValue(workload.SecretRefs),
		ImagePullSecrets: listValue(workload.ImagePullSecrets),
		Command:          listValue(workload.Command),
		Args:             listValue(workload.Args),
		InitContainers:   listValue(workload.InitContainers),
		FileMounts:       listValue(workload.FileMounts),
		CustomResources:  scaling.CustomResources,
		ResourceMode:     scaling.ResourceMode,
		Autoscaling:      scaling.Autoscaling,
		Metrics:          scaling.Metrics,
		CustomDomains:    listValue(scaling.CustomDomains),
	}
	if !plan.ResourceTier.IsNull() {
		tier := hyperfluid.ResourceTier(plan.ResourceTier.ValueString())
		body.ResourceTier = &tier
	}
	// `ports` replaces `port`, so only one of the two is ever sent.
	if ports != nil {
		body.Ports = listValue(ports)
		body.Port = nil
	}
	if tags != nil {
		body.Tags = tags
	}
	if src != nil {
		is, err := buildImageSource(*src)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("image_source"), "Invalid image source", err.Error())
			return
		}
		body.ImageSource = &is
		body.AlertOnSyncFailure = boolPtr(src.AlertOnSyncFailure)
	}

	appID, err := r.p.API.CreateContainerApp(ctx, r.p.OrgID, env, body)
	if err != nil {
		addWriteError(&resp.Diagnostics, "Failed to create container app", workload, err)
		return
	}
	if resp.Private != nil {
		resp.Diagnostics.Append(recordManagedAttributes(ctx, resp.Private, cfg)...)
	}

	if err := r.waitDeployed(ctx, appID, src != nil, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Container app did not become ready", err.Error())
		return
	}

	state, err := r.readState(ctx, appID, plan)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read container app after create", err.Error())
		return
	}
	state.Description = keepUntrimmed(plan.Description, state.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *containerAppResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior containerAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, err := r.readState(ctx, prior.ID.ValueString(), prior)
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read container app", err.Error())
		return
	}
	state.Description = keepUntrimmed(prior.Description, state.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *containerAppResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, cfg containerAppModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The config, not the plan: `ports` is Optional+Computed, so the plan carries
	// the prior value when the config omits it, and PATCH distinguishes the two —
	// an omitted `ports` leaves the existing entries alone, any list replaces them.
	ports, d := portInputs(ctx, cfg.Ports)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	// A workload list missing from the config is planned by unsetList: as state
	// when Terraform never set it, so it is not sent, or empty, which clears it.
	workload, d := workloadInputsFor(ctx, plan, &state)
	resp.Diagnostics.Append(d...)
	scaling, d := scalingInputsFor(ctx, plan, &state)
	resp.Diagnostics.Append(d...)
	volumeBackup, d := volumeBackupChange(ctx, plan.VolumeBackup, state.VolumeBackup)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	appID := state.ID.ValueString()
	resourceVersion := state.ResourceVersion
	body := hyperfluid.PatchContainerAppCrdRequestBody{
		Enabled:          nullable(boolPtr(plan.Enabled)),
		ExposeToInternet: nullable(boolPtr(plan.ExposeToInternet)),
		PortForward:      nullable(portForwardChange(plan.PortForward, state.PortForward)),
		VolumeBackup:     nullable(volumeBackup),
		Port:             nullable(int32PtrFromInt64(plan.Port)),
		Replicas:         nullable(int32PtrFromInt64(plan.Replicas)),
		HealthCheckPath:  nullable(stringPtr(plan.HealthCheckPath)),
		HealthCheckPort:  nullable(int32PtrFromInt64(plan.HealthCheckPort)),
		Env:              nullable(workload.Env),
		SecretRefs:       nullable(workload.SecretRefs),
		ImagePullSecrets: nullable(workload.ImagePullSecrets),
		Command:          nullable(workload.Command),
		Args:             nullable(workload.Args),
		InitContainers:   nullable(workload.InitContainers),
		FileMounts:       nullable(workload.FileMounts),
		CustomResources:  nullable(scaling.CustomResources),
		ResourceMode:     nullable(scaling.ResourceMode),
		Autoscaling:      nullable(scaling.Autoscaling),
		ClearAutoscaling: nullable(scaling.ClearAutoscaling),
		Metrics:          nullable(scaling.Metrics),
		ClearMetrics:     nullable(scaling.ClearMetrics),
		CustomDomains:    nullable(scaling.CustomDomains),
	}
	if !plan.ResourceTier.IsNull() {
		tier := hyperfluid.ResourceTier(plan.ResourceTier.ValueString())
		body.ResourceTier = hyperfluid.NewNullable(tier)
	}
	if ports != nil {
		body.Ports = nullable(ports)
		body.Port = nil
	}
	// An omitted path leaves the health check alone, so removing one is explicit.
	if plan.HealthCheckPath.IsNull() && !state.HealthCheckPath.IsNull() {
		body.ClearHealthCheck = hyperfluid.NewNullable(true)
		body.HealthCheckPort = nil
	}

	srcPlan, d := gitSourceFromObject(ctx, plan.ImageSource)
	resp.Diagnostics.Append(d...)
	srcState, d := gitSourceFromObject(ctx, state.ImageSource)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	switch {
	case srcPlan != nil:
		// The platform refuses image fields while a source is attached, and an
		// unchanged source is left alone so an edit elsewhere never re-registers it.
		if !plan.ImageSource.Equal(state.ImageSource) {
			is, err := buildImageSource(*srcPlan)
			if err != nil {
				resp.Diagnostics.AddAttributeError(path.Root("image_source"), "Invalid image source", err.Error())
				return
			}
			body.ImageSource = hyperfluid.NewNullable(is)
			body.AlertOnSyncFailure = nullable(boolPtr(srcPlan.AlertOnSyncFailure))
			if srcPlan.AlertOnSyncFailure.IsNull() && srcState != nil && !srcState.AlertOnSyncFailure.IsNull() {
				// Dropping the setting hands the choice back to the platform, which
				// raises the alert.
				body.AlertOnSyncFailure = hyperfluid.NewNullable(true)
			}
		}
	case srcState != nil:
		// Detaching pins the image the source last resolved; the literal image
		// is then applied on top of it. Detaching bumps the spec generation.
		if err := r.p.API.DetachImageSource(ctx, r.p.OrgID, appID); err != nil {
			resp.Diagnostics.AddError("Failed to detach the Git image source", err.Error())
			return
		}
		detached, err := r.p.API.GetContainerAppSpec(ctx, r.p.OrgID, appID)
		if err != nil {
			resp.Diagnostics.AddError("Failed to read container app after detaching its Git source", err.Error())
			return
		}
		resourceVersion = types.StringValue(detached.ResourceVersion)
		body.ImageRepository = nullable(stringPtr(plan.ImageRepository))
		body.ImageTag = nullable(stringPtr(plan.ImageTag))
	default:
		body.ImageRepository = nullable(stringPtr(plan.ImageRepository))
		body.ImageTag = nullable(stringPtr(plan.ImageTag))
	}
	body.ResourceVersion = nullable(stringPtr(resourceVersion)) // H4 optimistic concurrency

	if err := r.p.API.PatchContainerApp(ctx, r.p.OrgID, appID, body); err != nil {
		addWriteError(&resp.Diagnostics, "Failed to update container app", workload, err)
		return
	}
	if resp.Private != nil {
		resp.Diagnostics.Append(recordManagedAttributes(ctx, resp.Private, cfg)...)
	}
	if err := r.waitDeployed(ctx, appID, srcPlan != nil, &resp.Diagnostics); err != nil {
		resp.Diagnostics.AddError("Container app did not become ready after update", err.Error())
		return
	}

	meta, changed, d := metadataPatch(ctx, plan, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	if changed {
		if err := r.p.API.PatchContainerAppMetadata(ctx, r.p.OrgID, appID, meta); err != nil {
			resp.Diagnostics.AddError("Failed to update container app metadata", err.Error())
			return
		}
	}

	newState, err := r.readState(ctx, appID, plan)
	if err != nil {
		resp.Diagnostics.AddError("Failed to read container app after update", err.Error())
		return
	}
	newState.Description = keepUntrimmed(plan.Description, newState.Description)
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// metadataPatch holds the display name, description and tags that differ from
// state. A removed description is sent blank, which the API takes as clearing it.
func metadataPatch(ctx context.Context, plan, state containerAppModel) (hyperfluid.PatchContainerAppRequestBody, bool, diag.Diagnostics) {
	var body hyperfluid.PatchContainerAppRequestBody
	changed := false
	if !plan.DisplayName.IsUnknown() && !plan.DisplayName.Equal(state.DisplayName) {
		body.Name = nullable(stringPtr(plan.DisplayName))
		changed = true
	}
	if !plan.Description.Equal(state.Description) {
		body.Description = hyperfluid.NewNullable(plan.Description.ValueString())
		changed = true
	}
	if !plan.Tags.IsUnknown() && !plan.Tags.Equal(state.Tags) {
		tags, d := listToStringSlice(ctx, plan.Tags)
		if d.HasError() {
			return body, false, d
		}
		if tags == nil {
			tags = []string{}
		}
		body.Tags = hyperfluid.NewNullable(tags)
		changed = true
	}
	return body, changed, nil
}

// keepUntrimmed returns the configured description when the API's copy is the
// same text trimmed, as a heredoc's trailing newline comes back, so the config
// never reads as drift.
func keepUntrimmed(configured, read types.String) types.String {
	if configured.IsNull() || configured.IsUnknown() {
		return read
	}
	trimmed := strings.TrimSpace(configured.ValueString())
	if (trimmed == "" && read.IsNull()) || trimmed == read.ValueString() {
		return configured
	}
	return read
}

func (r *containerAppResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state containerAppModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	appID := state.ID.ValueString()
	if err := r.p.API.DeleteContainerApp(ctx, r.p.OrgID, appID); err != nil {
		resp.Diagnostics.AddError("Failed to delete container app", err.Error())
		return
	}
	if err := pollGoneOn404(ctx, containerAppWaitTimeout, func() error {
		_, err := r.p.API.GetContainerAppStatus(ctx, r.p.OrgID, appID)
		return err
	}); err != nil {
		resp.Diagnostics.AddError("Container app still present after delete", err.Error())
	}
}

func (r *containerAppResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// waitReady blocks until the rollout has converged to the reconciled spec's
// desired replica count. It reads desired from the spec (not the status) so it
// doesn't return prematurely on the transient desired=0 the status reports
// before the operator scales the workload up.
func (r *containerAppResource) waitReady(ctx context.Context, appID string) error {
	_, err := waitForReady(ctx, containerAppWaitTimeout, func() (*hyperfluid.ContainerAppResponse, bool, error) {
		spec, err := r.p.API.GetContainerAppSpec(ctx, r.p.OrgID, appID)
		if err != nil {
			return nil, false, err
		}
		st, err := r.p.API.GetContainerAppStatus(ctx, r.p.OrgID, appID)
		if err != nil {
			return nil, false, err
		}
		var want int32
		if spec.Enabled {
			want = spec.Replicas
		}
		// An autoscaler picks the count itself: any converged count it may
		// choose will do.
		if a := spec.Autoscaling; spec.Enabled && a != nil {
			lowest := int32(1)
			if a.MinReplicas != nil {
				lowest = *a.MinReplicas
			}
			want = st.DesiredReplicas
			if want < lowest {
				return st, false, nil
			}
		}
		ready := st.DesiredReplicas == want &&
			st.AvailableReplicas == want &&
			st.UpdatedReadyReplicas == want
		return st, ready, nil
	})
	return err
}

// waitDeployed waits for the app to converge. A Git-sourced app has no image
// until the platform's first check resolves one, so that comes first; a check
// that fails or is slow is reported as a warning, not an error, because the
// platform keeps retrying it and the app is created either way.
func (r *containerAppResource) waitDeployed(ctx context.Context, appID string, gitSourced bool, diags *diag.Diagnostics) error {
	if !gitSourced {
		return r.waitReady(ctx, appID)
	}
	spec, err := waitForReady(ctx, containerAppWaitTimeout, func() (*hyperfluid.ContainerAppCrdSpecResponse, bool, error) {
		spec, err := r.p.API.GetContainerAppSpec(ctx, r.p.OrgID, appID)
		if err != nil {
			return nil, false, err
		}
		st := spec.ImageSourceStatus
		return spec, st != nil && (st.Resolved != nil || st.Error != nil), nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		diags.AddWarning("Git image source not synced yet",
			"The platform has not finished its first check of the repository ("+err.Error()+"). The app is "+
				"created and will deploy once a check succeeds; see `sync_error` and `resolved_image`.")
		return nil
	}
	if st := spec.ImageSourceStatus; st.Error != nil {
		diags.AddWarning("Git image source check failed",
			"The platform could not resolve an image from the repository: "+*st.Error+". The app keeps running "+
				"its last good image, if it has one, and the check is retried.")
		return nil
	}
	return r.waitReady(ctx, appID)
}

// readState is readInto for the resource: the image the platform resolved from
// a Git source lives in the computed attributes, so image_repository and
// image_tag stay null and never disagree with a config that leaves them out.
func (r *containerAppResource) readState(ctx context.Context, appID string, prior containerAppModel) (containerAppModel, error) {
	m, err := r.readInto(ctx, appID, prior)
	if err != nil {
		return m, err
	}
	if !m.ImageSource.IsNull() {
		m.ImageRepository = types.StringNull()
		m.ImageTag = types.StringNull()
	}
	return m, nil
}

func containerAppPorts(ctx context.Context, ports []hyperfluid.ContainerAppPortResponse) (types.List, diag.Diagnostics) {
	out := make([]containerAppPortModel, 0, len(ports))
	for _, p := range ports {
		out = append(out, containerAppPortModel{
			Name:     optString(p.Name),
			Port:     types.Int64Value(int64(p.ContainerPort)),
			Protocol: types.StringValue(portProtocolOf(p.Protocol, p.AppProtocol)),
			Primary:  types.BoolValue(p.Primary),
		})
	}
	return types.ListValueFrom(ctx, containerAppPortType(), out)
}

// portInputs converts a configured `ports` into the API input. Returns nil when
// the config leaves it out, which the caller sends as an absent field, and a
// pointer to an empty slice for `ports = []`, which is sent as `[]`: the API
// reads that as an app listening on no port.
func portInputs(ctx context.Context, list types.List) (*[]hyperfluid.ContainerAppPortInput, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []containerAppPortModel
	d := list.ElementsAs(ctx, &models, false)
	if d.HasError() {
		return nil, d
	}
	out := make([]hyperfluid.ContainerAppPortInput, 0, len(models))
	for _, m := range models {
		in := hyperfluid.ContainerAppPortInput{
			Name:          m.Name.ValueString(),
			ContainerPort: int32(m.Port.ValueInt64()),
		}
		protocol := m.Protocol.ValueString()
		// Read from the config, which does not carry the schema's default.
		if m.Protocol.IsNull() {
			protocol = "HTTP"
		}
		if wire, ok := wireProtocols[protocol]; ok {
			in.Protocol = &wire.protocol
			in.AppProtocol = wire.appProtocol
		}
		if !m.Primary.IsNull() && !m.Primary.IsUnknown() {
			in.Primary = m.Primary.ValueBoolPointer()
		}
		out = append(out, in)
	}
	return &out, d
}

// primaryPort reads the single port this schema exposes. The API's `port` is
// deprecated in favour of `ports`, and is null for an app whose ports were set
// through the newer field, so fall back to the entry flagged primary.
func primaryPort(spec *hyperfluid.ContainerAppCrdSpecResponse) types.Int64 {
	// The API folds a legacy single port into `ports`, so an empty list is an app
	// listening on no port, whatever stale legacy `port` its spec still carries.
	if len(spec.Ports) == 0 {
		return types.Int64Null()
	}
	if spec.Port != nil {
		return types.Int64Value(int64(*spec.Port))
	}
	for _, p := range spec.Ports {
		if p.Primary {
			return types.Int64Value(int64(p.ContainerPort))
		}
	}
	return types.Int64Null()
}

// primaryPortFollowsPorts plans the computed `port` from state only while
// `ports` stays as it is: a new list can move or drop the primary port, which
// state would then contradict after apply.
type primaryPortFollowsPorts struct{}

func (primaryPortFollowsPorts) Description(context.Context) string {
	return "Keeps the prior value unless the configured ports change."
}

func (m primaryPortFollowsPorts) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (primaryPortFollowsPorts) PlanModifyInt64(ctx context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsUnknown() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var cfgPorts, planPorts, statePorts types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("ports"), &cfgPorts)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("ports"), &planPorts)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("ports"), &statePorts)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// An omitted `ports` is never sent, so the app keeps its primary port.
	if cfgPorts.IsNull() || planPorts.Equal(statePorts) {
		resp.PlanValue = req.StateValue
	}
}

// importedApp is the prior model of an app read with nothing to carry over, as
// on import or from the data source.
func importedApp() containerAppModel {
	return containerAppModel{
		ResourceTier:    types.StringNull(),
		ImageSource:     nullImageSource(),
		CustomResources: types.ObjectNull(containerAppCustomResourcesTypes()),
		VolumeBackup:    types.ObjectNull(volumeBackupType.AttrTypes),
	}
}

// readInto builds the model from both views. From prior it carries
// resource_tier, the order of env_vars, and how image_source and
// custom_resources were written, which the spec cannot tell apart from what
// the platform resolved.
func (r *containerAppResource) readInto(ctx context.Context, appID string, prior containerAppModel) (containerAppModel, error) {
	spec, err := r.p.API.GetContainerAppSpec(ctx, r.p.OrgID, appID)
	if err != nil {
		return containerAppModel{}, err
	}
	status, err := r.p.API.GetContainerAppStatus(ctx, r.p.OrgID, appID)
	if err != nil {
		return containerAppModel{}, err
	}
	ports, d := containerAppPorts(ctx, spec.Ports)
	if d.HasError() {
		return containerAppModel{}, errors.New("failed to convert container app ports")
	}
	tags, d := stringSliceToList(ctx, status.Tags)
	if d.HasError() {
		return containerAppModel{}, errors.New("failed to convert container app tags")
	}

	priorSource, d := gitSourceFromObject(ctx, prior.ImageSource)
	if d.HasError() {
		return containerAppModel{}, errors.New("failed to read the prior image_source block")
	}
	imageSource, err := gitSourceToObject(spec.ImageSource, spec.AlertOnSyncFailure, priorSource)
	if err != nil {
		return containerAppModel{}, err
	}
	gs := nullGitStatus()
	if spec.ImageSource != nil {
		gs = gitStatusFrom(spec.ImageSourceStatus)
	}
	workload, d := workloadFrom(ctx, spec, prior.EnvVars)
	if d.HasError() {
		return containerAppModel{}, errors.New("failed to convert the container app's workload")
	}
	priorCustom := prior.CustomResources
	if priorCustom.IsNull() || priorCustom.IsUnknown() {
		priorCustom = types.ObjectNull(containerAppCustomResourcesTypes())
	}
	scaling, d := scalingFrom(ctx, spec, priorCustom)
	if d.HasError() {
		return containerAppModel{}, errors.New("failed to convert the container app's sizing, scaling and domains")
	}
	priorTier := prior.ResourceTier
	if priorTier.IsUnknown() {
		priorTier = types.StringNull()
	}
	volumeBackup, err := volumeBackupObject(ctx, r.p.API, r.p.OrgID, status.HarborID.String(),
		spec.VolumeBackupEnabled, spec.VolumeBackupTarget, prior.VolumeBackup)
	if err != nil {
		return containerAppModel{}, err
	}

	m := containerAppModel{
		ID:                   types.StringValue(appID),
		Env:                  types.StringValue(status.HarborID.String()),
		Name:                 types.StringValue(status.Slug),
		Slug:                 types.StringValue(status.Slug),
		DisplayName:          types.StringValue(status.Name),
		Description:          optString(status.Description),
		Tags:                 tags,
		ImageRepository:      optNonEmpty(&spec.ImageRepository),
		ImageTag:             optNonEmpty(&spec.ImageTag),
		Port:                 primaryPort(spec),
		Replicas:             types.Int64Value(int64(spec.Replicas)),
		Enabled:              types.BoolValue(spec.Enabled),
		ExposeToInternet:     types.BoolValue(spec.ExposeToInternet),
		PortForward:          optBool(spec.PortForward),
		PortForwardAllowed:   optBool(spec.PortForwardAllowed),
		VolumeBackup:         volumeBackup,
		ResourceTier:         priorTier,
		HealthCheckPath:      optString(spec.HealthCheckPath),
		HealthCheckPort:      optInt64FromInt32(spec.HealthCheckPort),
		ResourceVersion:      types.StringValue(spec.ResourceVersion),
		CPURequest:           optString(spec.CPURequest),
		CPULimit:             optString(spec.CPULimit),
		MemoryRequest:        optString(spec.MemoryRequest),
		MemoryLimit:          optString(spec.MemoryLimit),
		Phase:                optString(status.Phase),
		Endpoint:             optString(status.Endpoint),
		DesiredReplicas:      types.Int64Value(int64(status.DesiredReplicas)),
		AvailableReplicas:    types.Int64Value(int64(status.AvailableReplicas)),
		Ports:                ports,
		ImageSource:          imageSource,
		ResolvedImage:        gs.ResolvedImage,
		ResolvedRef:          gs.ResolvedRef,
		Revision:             gs.Revision,
		LastSyncedAt:         gs.LastSyncedAt,
		SyncError:            gs.SyncError,
		EnvVars:              workload.EnvVars,
		ImagePullSecrets:     workload.ImagePullSecrets,
		Command:              workload.Command,
		Args:                 workload.Args,
		InitContainers:       workload.InitContainers,
		FileMounts:           workload.FileMounts,
		CustomResources:      scaling.CustomResources,
		ResourceMode:         scaling.ResourceMode,
		Autoscaling:          scaling.Autoscaling,
		Metrics:              scaling.Metrics,
		CustomDomains:        scaling.CustomDomains,
		CustomDomainStatuses: scaling.CustomDomainStatuses,
		ImageDigest:          scaling.ImageDigest,
		TagIsFloating:        scaling.TagIsFloating,
	}
	return m, nil
}
