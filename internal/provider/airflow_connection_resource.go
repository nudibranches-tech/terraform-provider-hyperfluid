// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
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

// airflow_connection_resource.go — a managed Airflow connection: the platform
// resolves a database, a bucket or a Trino catalog, puts the credential in place
// and writes the Airflow connection row itself, so a DAG asks for `conn_id` and
// never holds a secret.
//
// The three target kinds are not three variations on one shape. A Postgres or
// bucket connection gets an identity the platform MINTS for it, which is what
// `permission_level` scales. A Trino connection carries the environment's own
// service account instead — the platform provisions nothing, every query is
// decided server-side against grants the customer already owns, and so there is
// no authority for a level to scale: `permission_level` does not apply to it and
// the API refuses it. That is why the Trino target is the only one that is more
// than a name (it needs a `catalog`), and the only one
// with an attribute the others have no answer for.
//
// Two names, and they are not interchangeable: `conn_id` is what the DAG asks
// for, `name` is the connection object's own name and the only one the API
// accepts in a URL. Everything here is keyed by `conn_id` and resolved through
// the client wrapper.

var (
	_ resource.Resource                     = &airflowConnectionResource{}
	_ resource.ResourceWithConfigure        = &airflowConnectionResource{}
	_ resource.ResourceWithImportState      = &airflowConnectionResource{}
	_ resource.ResourceWithConfigValidators = &airflowConnectionResource{}
)

// airflowConnectionWaitTimeout is short next to the environment's own: a
// connection provisions no infrastructure, it resolves an existing target,
// mints a scoped credential and writes one Airflow row.
const airflowConnectionWaitTimeout = 5 * time.Minute

// Phases the connection controller publishes.
const (
	airflowConnectionPhaseReady     = "Ready"
	airflowConnectionPhaseParked    = "Parked"
	airflowConnectionPhaseCollision = "Collision"
	airflowConnectionPhaseFailed    = "Failed"
)

// airflowPermissionLevels are the only two levels a connection can pin. What
// each means depends on the target: database grants for a Postgres connection,
// the S3 verbs of a scoped object-store identity for a bucket one. A Trino
// connection has no answer at all — see permission_level's ConflictsWith.
var airflowPermissionLevels = []string{
	string(hyperfluid.AirflowConnectionPermissionLevelViewer),
	string(hyperfluid.AirflowConnectionPermissionLevelEditor),
}

// The catalog rules, mirrored from the CRD's own CEL validations
// (`^[A-Za-z0-9_-]+$`, 1..63) for the same reason the conn_id rules are: the
// console API bounds only the length, so a bad charset is refused by the
// Kubernetes API server — which happens during the apply, after the environment
// and the dock this connection depends on already exist. The value travels to
// the coordinator as an HTTP header, which is why the charset is pinned at all.
var airflowCatalogPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

const airflowCatalogMaxLen = 63

// The conn_id rules the platform enforces, mirrored so they land at plan time.
// Discovering them as a 400 halfway through an apply is the wrong place: by
// then the environment, database or bucket this connection depends on already
// exist, and because `conn_id` forces replacement the mistake cannot be
// corrected in place. The same three rules are written twice on the platform
// side — `valid_conn_id` plus `is_reserved_connection_id` at the API, and a CEL
// validation on the CRD — so a declaration that gets past these is accepted by
// the API server too.
var (
	// airflowConnIDPattern is the accepted charset: ASCII letters and digits,
	// underscore, dot and hyphen, and nothing else. A space is the usual way to
	// trip it.
	airflowConnIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

	// airflowConnectionReservedIDs are the ids the platform keeps for the rows
	// it writes itself: the DAG bucket connection and the default one. The API
	// refuses a declaration that claims one, and so does the operator when a CR
	// is written directly, so refusing it here only moves the same answer
	// earlier.
	airflowConnectionReservedIDs = []string{"dag_bucket_s3", "hyperfluid_default"}
)

// airflowConnIDMaxBytes is the API's own bound, counted the same way it counts
// it: bytes. Only ASCII gets past the charset above, so bytes and characters
// agree for every id that can be valid in the first place.
const airflowConnIDMaxBytes = 200

func NewAirflowConnectionResource() resource.Resource {
	return &airflowConnectionResource{}
}

type airflowConnectionResource struct {
	p *providerData
}

type airflowConnectionModel struct {
	ID                   types.String `tfsdk:"id"`
	Airflow              types.String `tfsdk:"airflow"`
	ConnID               types.String `tfsdk:"conn_id"`
	ManagedPostgresqlRef types.String `tfsdk:"managed_postgresql_ref"`
	BucketRef            types.String `tfsdk:"bucket_ref"`
	TrinoRef             types.String `tfsdk:"trino_ref"`
	Catalog              types.String `tfsdk:"catalog"`
	PermissionLevel      types.String `tfsdk:"permission_level"`

	// computed
	Name                            types.String `tfsdk:"name"`
	ConnectionType                  types.String `tfsdk:"connection_type"`
	ResolvedPermissionLevel         types.String `tfsdk:"resolved_permission_level"`
	PermissionLevelApplies          types.Bool   `tfsdk:"permission_level_applies"`
	Phase                           types.String `tfsdk:"phase"`
	SpecObserved                    types.Bool   `tfsdk:"spec_observed"`
	SourceApplied                   types.Bool   `tfsdk:"source_applied"`
	Collision                       types.Bool   `tfsdk:"collision"`
	CollisionExistingConnectionType types.String `tfsdk:"collision_existing_connection_type"`
	Conditions                      types.List   `tfsdk:"conditions"`
}

type airflowConnectionConditionModel struct {
	Type    types.String `tfsdk:"type"`
	Status  types.String `tfsdk:"status"`
	Reason  types.String `tfsdk:"reason"`
	Message types.String `tfsdk:"message"`
}

func airflowConnectionConditionType() attr.Type {
	return types.ObjectType{AttrTypes: map[string]attr.Type{
		"type":    types.StringType,
		"status":  types.StringType,
		"reason":  types.StringType,
		"message": types.StringType,
	}}
}

func (r *airflowConnectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_airflow_connection"
}

// ConfigValidators enforces the shape of the target at plan time. The API
// answers 400 for every one of these, but discovering that during apply — after
// the rest of the configuration has already been created — is the wrong place to
// learn it, and a check written inside Create could only ever fire there.
//
// Two rules, and they are separate statements. "Exactly one target" is about the
// three references. "A Trino target is a dock AND a catalog" is about one target
// being fully specified: the catalog is required because Airflow's own hook
// defaults it to a catalog that exists on no Hyperfluid dock, so a dock without
// one aims every query at something that is not there — and a catalog without a
// dock is a field with no target to belong to. Spelling it as one
// RequiredTogether keeps both directions in one place; the third rule
// (`catalog` needs a dock, `permission_level` refuses one) sits on the
// attributes themselves, where the diagnostic can name the attribute at fault.
func (r *airflowConnectionResource) ConfigValidators(_ context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{
		resourcevalidator.ExactlyOneOf(
			path.MatchRoot("managed_postgresql_ref"),
			path.MatchRoot("bucket_ref"),
			path.MatchRoot("trino_ref"),
		),
		resourcevalidator.RequiredTogether(
			path.MatchRoot("trino_ref"),
			path.MatchRoot("catalog"),
		),
	}
}

func (r *airflowConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computedStr := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, MarkdownDescription: desc}
	}
	computedBool := func(desc string) schema.BoolAttribute {
		return schema.BoolAttribute{Computed: true, MarkdownDescription: desc}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "An Airflow connection the platform manages, with a scoped credential that never " +
			"reaches Terraform state. It targets exactly one of `managed_postgresql_ref`, `bucket_ref` or `trino_ref`. " +
			"Import with `<airflow_id>/<conn_id>`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Identifier `<airflow_id>/<conn_id>`, also the import id.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"airflow": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Id of the `hyperfluid_airflow` environment this connection belongs to. " +
					"Changing this forces a new connection.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"conn_id": schema.StringAttribute{
				Required: true,
				MarkdownDescription: "Connection id a DAG asks Airflow for, unique in the environment: ASCII " +
					"letters, digits, `_`, `.` and `-`, up to 200 bytes, not `dag_bucket_s3` or `hyperfluid_default`. " +
					"Changing this forces a new connection.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, airflowConnIDMaxBytes),
					stringvalidator.RegexMatches(airflowConnIDPattern,
						"must contain only ASCII letters, digits, underscore, dot or hyphen"),
					stringvalidator.NoneOf(airflowConnectionReservedIDs...),
				},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"managed_postgresql_ref": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Name of a `hyperfluid_managed_postgresql` in the same environment to connect to. " +
					"Exactly one of this, `bucket_ref` and `trino_ref` must be set.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 63)},
			},
			"bucket_ref": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Full name of a `hyperfluid_bucket` in the same environment to connect to. Exactly " +
					"one of this, `managed_postgresql_ref` and `trino_ref` must be set.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 63)},
			},
			"trino_ref": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Name of a Trino Data Dock in the same environment to connect to; requires " +
					"`catalog`. The connection uses the environment's service account, so grant that account what the DAGs need.",
				Validators: []validator.String{stringvalidator.LengthBetween(1, 63)},
			},
			"catalog": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "Default Trino catalog for unqualified table names, required with `trino_ref` and " +
					"refused without it: ASCII letters, digits, `_` and `-`, at most 63 characters.",
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, airflowCatalogMaxLen),
					stringvalidator.RegexMatches(airflowCatalogPattern,
						"must contain only ASCII letters, digits, underscore or hyphen"),
				},
			},
			"permission_level": schema.StringAttribute{
				// Optional and deliberately NOT Computed, and never defaulted
				// here. Leaving it out is its own state: the platform resolves
				// its default on every reconcile, so an unpinned connection
				// follows a default that may later be narrowed, while a pinned
				// one keeps exactly what it asked for. Writing `viewer` into
				// the object on the user's behalf would erase that difference
				// permanently.
				Optional: true,
				MarkdownDescription: "Access level on the target, `viewer` or `editor`; omitted, the platform default " +
					"applies. Not allowed with `trino_ref`, and removing it forces a new connection.",
				Validators: []validator.String{
					stringvalidator.OneOf(airflowPermissionLevels...),
					stringvalidator.ConflictsWith(path.MatchRoot("trino_ref")),
				},
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							resp.RequiresReplace = airflowConnectionUnpinRequiresReplace(req.StateValue, req.ConfigValue)
						},
						"Removing permission_level forces a new connection.",
						"Removing `permission_level` forces a new connection: the API cannot un-pin a level in place.",
					),
				},
			},

			"name":            computedStr("Name the platform gave the connection object, different from `conn_id`."),
			"connection_type": computedStr("Airflow `conn_type`: `postgres`, `aws` for a bucket, or `hyperfluid_trino`."),
			"resolved_permission_level": computedStr("Access level in force, pinned or the platform default. " +
				"Meaningless when `permission_level_applies` is false."),
			"permission_level_applies": computedBool("Whether `permission_level` applies to this connection's type; false for Trino."),
			"phase": computedStr("Lifecycle phase: `Pending`, `WaitingForDependency`, `Collision`, " +
				"`TakingOver`, `Applying`, `Ready`, `Parked` (environment asleep), `Deleting` or `Failed`."),
			"spec_observed":  computedBool("Whether the platform has processed the current configuration."),
			"source_applied": computedBool("Whether the credential has actually been applied to the target."),
			"collision": computedBool("Whether a connection this platform does not manage already holds `conn_id`. " +
				"The connection is then not applied until it is taken over from the console or `hfctl`."),
			"collision_existing_connection_type": computedStr("Type of the connection already holding `conn_id`, on a collision."),
			"conditions": schema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Status conditions behind `phase`, with the reason a connection does not apply.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"type":    computedStr("Condition type."),
						"status":  computedStr("`True`, `False` or `Unknown`."),
						"reason":  computedStr("Machine-readable reason."),
						"message": computedStr("Human-readable explanation."),
					},
				},
			},
		},
	}
}

// airflowConnectionUnpinRequiresReplace reports whether dropping
// `permission_level` from the configuration has to be applied by replacing the
// connection. Un-pinning is not expressible through PATCH — the API reads the
// field only when it is present — so a removed attribute would otherwise leave
// yesterday's pin in force while state claimed the platform default was back.
// Raising or lowering a pin, and adding one, are all in-place changes.
func airflowConnectionUnpinRequiresReplace(state, config types.String) bool {
	return !state.IsNull() && config.IsNull()
}

// airflowConnectionTargetChanged reports whether the target payload has to be
// re-sent. Every field of it counts, not just the three references: the API
// treats a target edit as a replacement of the whole payload and refuses
// `catalog` arriving without `trino_ref`, so a change to it is still a change
// to the target and has to carry the dock with it.
func airflowConnectionTargetChanged(plan, state airflowConnectionModel) bool {
	return !plan.ManagedPostgresqlRef.Equal(state.ManagedPostgresqlRef) ||
		!plan.BucketRef.Equal(state.BucketRef) ||
		!plan.TrinoRef.Equal(state.TrinoRef) ||
		!plan.Catalog.Equal(state.Catalog)
}

func (r *airflowConnectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *airflowConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan airflowConnectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	airflowID := plan.Airflow.ValueString()
	connID := plan.ConnID.ValueString()

	// POST is not "create this conn_id or fail". The platform derives the
	// connection object's name from (environment, conn_id), and when that name
	// is already taken it allocates `conn_id-1`, `conn_id-2`, … rather than
	// refusing — right for a console form, wrong for a declaration that named
	// one specific id. Look before writing, so a conn_id that is already
	// managed here is a plain "import it instead" and not a second,
	// credential-bearing connection under an id nobody declared.
	existing, err := r.p.API.FindAirflowConnection(ctx, r.p.OrgID, airflowID, connID)
	switch {
	case err == nil:
		summary, detail := airflowConnectionExistsDiagnostic(connID, airflowID, existing)
		resp.Diagnostics.AddError(summary, detail)
		return
	case errors.Is(err, client.ErrNotFound):
		// Free, as the plan assumed.
	default:
		resp.Diagnostics.AddError("Failed to check for an existing Airflow connection", err.Error())
		return
	}

	body := hyperfluid.CreateAirflowConnectionRequest{
		ConnID:               connID,
		ManagedPostgresqlRef: stringPtr(plan.ManagedPostgresqlRef),
		BucketRef:            stringPtr(plan.BucketRef),
		TrinoRef:             stringPtr(plan.TrinoRef),
		Catalog:              stringPtr(plan.Catalog),
	}
	// Absent stays absent: a body that materialised the platform default would
	// pin it into the object and destroy the "unpinned" state for good, which is
	// why it goes through a converter that keeps null null rather than through a
	// zero value.
	if level := stringPtr(plan.PermissionLevel); level != nil {
		body.PermissionLevel = ptr(hyperfluid.AirflowConnectionPermissionLevel(*level))
	}

	created, err := r.p.API.CreateAirflowConnection(ctx, r.p.OrgID, airflowID, body)
	if err != nil {
		resp.Diagnostics.AddError("Failed to create Airflow connection", err.Error())
		return
	}
	// The look-first above closes the ordinary case but cannot close the race:
	// a concurrent create can land between the list and the POST, and then the
	// platform allocates a suffixed id instead of answering 409. Storing that
	// would fail the apply on an inconsistent result, and because `conn_id`
	// forces replacement the next plan would destroy the suffixed connection
	// and re-create it into the same collision, for good. Hand the credential
	// back and stop instead.
	if created.ConnID != connID {
		removalErr := r.removeConnection(ctx, airflowID, created.Name)
		summary, detail := airflowConnectionRenamedDiagnostic(connID, created.ConnID, created.Name, removalErr)
		resp.Diagnostics.AddError(summary, detail)
		return
	}

	settled, err := r.waitApplied(ctx, airflowID, created.Name)
	if err != nil {
		// The connection EXISTS from here on: the POST succeeded and only the
		// wait did not. Persisting what we know before returning the error is
		// what keeps it inside Terraform's world — a bare `return` here leaves
		// an object that state never learned about, so the next plan cannot
		// refresh it and `destroy` cannot remove it, and the only ways out are
		// an import or deleting it by hand. With the id stored, the next
		// `apply` reconciles it and `destroy` cleans it up.
		partial, d := airflowConnectionToModel(ctx, airflowID, created)
		if d.HasError() {
			// Mapping failed, so there is no model to store — but the object
			// still exists and holds a live credential on tenant data. Fall
			// back to the identifier alone rather than silently storing
			// nothing, which is the orphan this whole branch exists to avoid,
			// and surface why the full state could not be written.
			resp.Diagnostics.Append(d...)
			resp.Diagnostics.Append(resp.State.SetAttribute(
				ctx, path.Root("id"), airflowID+"/"+connID)...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("airflow"), airflowID)...)
			resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("conn_id"), connID)...)
		} else {
			resp.Diagnostics.Append(resp.State.Set(ctx, partial)...)
		}
		resp.Diagnostics.AddError(
			"Airflow connection did not become ready",
			err.Error()+"\n\nThe connection was created and is now tracked in state, so it is not "+
				"orphaned: fix the cause and re-apply, or run `terraform destroy` to remove it.")
		return
	}
	state, d := airflowConnectionToModel(ctx, airflowID, settled)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *airflowConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prior airflowConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}
	airflowID := prior.Airflow.ValueString()
	// Resolved by conn_id rather than by the stored name, so an imported
	// connection — which knows only the conn_id — takes the same path.
	conn, err := r.p.API.FindAirflowConnection(ctx, r.p.OrgID, airflowID, prior.ConnID.ValueString())
	if errors.Is(err, client.ErrNotFound) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to read Airflow connection", err.Error())
		return
	}
	state, d := airflowConnectionToModel(ctx, airflowID, conn)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *airflowConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state airflowConnectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var body hyperfluid.PatchAirflowConnectionRequest
	// A retarget replaces the whole payload, so the new reference is sent on its
	// own and the abandoned one is simply absent — a body carrying two of them is
	// the one shape the platform refuses outright. `catalog` is part of a Trino
	// payload rather than a field beside it: the API refuses either without
	// `trino_ref`, so changing only the catalog still names the dock again.
	// Sending the whole payload whenever any part of it moved is what makes that
	// true.
	if airflowConnectionTargetChanged(plan, state) {
		body.ManagedPostgresqlRef = nullable(stringPtr(plan.ManagedPostgresqlRef))
		body.BucketRef = nullable(stringPtr(plan.BucketRef))
		body.TrinoRef = nullable(stringPtr(plan.TrinoRef))
		body.Catalog = nullable(stringPtr(plan.Catalog))
	}
	// Only a present level is read by the API, which is why removing the pin
	// forces replacement (see the schema) and never reaches this path. A plan
	// that targets Trino has no level to send either — the two cannot both be in
	// the configuration — so this stays absent rather than having to be cleared.
	if !plan.PermissionLevel.Equal(state.PermissionLevel) {
		if level := stringPtr(plan.PermissionLevel); level != nil {
			body.PermissionLevel = hyperfluid.NewNullable(hyperfluid.AirflowConnectionPermissionLevel(*level))
		}
	}

	airflowID := state.Airflow.ValueString()
	name, err := r.connectionName(ctx, airflowID, state)
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve the Airflow connection", err.Error())
		return
	}
	if err := r.p.API.PatchAirflowConnection(ctx, r.p.OrgID, airflowID, name, body); err != nil {
		resp.Diagnostics.AddError("Failed to update Airflow connection", err.Error())
		return
	}
	settled, err := r.waitApplied(ctx, airflowID, name)
	if err != nil {
		resp.Diagnostics.AddError("Airflow connection did not become ready after update", err.Error())
		return
	}
	newState, d := airflowConnectionToModel(ctx, airflowID, settled)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *airflowConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state airflowConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	airflowID := state.Airflow.ValueString()
	name, err := r.connectionName(ctx, airflowID, state)
	if errors.Is(err, client.ErrNotFound) {
		// Already gone; nothing to delete.
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Failed to resolve the Airflow connection", err.Error())
		return
	}
	if err := r.removeConnection(ctx, airflowID, name); err != nil {
		resp.Diagnostics.AddError("Failed to delete Airflow connection", err.Error())
	}
}

// removeConnection deletes a connection and waits for it to be gone. Both
// callers need that confirmation, and for the same reason: what a connection put
// in place — a scoped database role, an object-store identity, or the in-cluster
// path a Trino connection opened — is released by the object's finalizer, so a
// 204 is an acceptance and not a release. A finalizer that cannot finish leaves
// that access live on tenant data, which is precisely what the caller has to be
// able to tell the user about. A 404 needs nothing further: it is the state the
// poll waits for.
func (r *airflowConnectionResource) removeConnection(ctx context.Context, airflowID, name string) error {
	return airflowConnectionRemove(ctx, airflowConnectionWaitTimeout,
		func() error { return r.p.API.DeleteAirflowConnection(ctx, r.p.OrgID, airflowID, name) },
		func() error {
			_, err := r.p.API.GetAirflowConnection(ctx, r.p.OrgID, airflowID, name)
			return err
		})
}

// airflowConnectionRemove is removeConnection's logic over injected calls: ask
// for the delete, then poll until the object is actually gone. An unconfirmed
// removal is reported as such rather than as a success, because the caller's
// diagnostic turns on whether the user still has something to clean up.
func airflowConnectionRemove(ctx context.Context, timeout time.Duration, del, get func() error) error {
	if err := del(); err != nil {
		return err
	}
	if err := pollGoneOn404(ctx, timeout, get); err != nil {
		return fmt.Errorf("the delete was accepted but the connection is still present: %w", err)
	}
	return nil
}

// connectionName returns the object name the API addresses this connection by.
// It is in state after any read, but an import followed by an apply with
// refresh disabled can reach a write with only the conn_id known, and a write
// to an empty name is a request to a different URL altogether.
func (r *airflowConnectionResource) connectionName(ctx context.Context, airflowID string, state airflowConnectionModel) (string, error) {
	if name := state.Name.ValueString(); name != "" {
		return name, nil
	}
	conn, err := r.p.API.FindAirflowConnection(ctx, r.p.OrgID, airflowID, state.ConnID.ValueString())
	if err != nil {
		return "", err
	}
	return conn.Name, nil
}

// ImportState parses "<airflow_id>/<conn_id>" — the conn_id, not the object
// name, because the conn_id is the identifier a user knows. Read resolves it
// into the name the API addresses.
func (r *airflowConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	airflowID, connID, err := splitID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid import id",
			"expected an import id in the form \"<airflow_id>/<conn_id>\", got "+fmt.Sprintf("%q", req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("airflow"), airflowID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("conn_id"), connID)...)
}

// waitApplied blocks until the connection settles on a projection the platform
// has actually observed; airflowConnectionSettled below is what each poll
// means by "settled", and why.
func (r *airflowConnectionResource) waitApplied(ctx context.Context, airflowID, name string) (*hyperfluid.AirflowConnectionResponse, error) {
	var last *hyperfluid.AirflowConnectionResponse
	settled, err := waitForReady(ctx, airflowConnectionWaitTimeout, func() (*hyperfluid.AirflowConnectionResponse, bool, error) {
		conn, err := r.p.API.GetAirflowConnection(ctx, r.p.OrgID, airflowID, name)
		if err != nil {
			return nil, false, err
		}
		last = conn
		done, err := airflowConnectionSettled(conn)
		if err != nil {
			return nil, false, err
		}
		return conn, done, nil
	})
	if err == nil {
		return settled, nil
	}
	if last != nil {
		return nil, fmt.Errorf("%w (last reported phase %q: %s)", err, last.Phase, airflowConnectionDetail(last))
	}
	return nil, err
}

// airflowConnectionSettled reads one projection for the wait: (true, nil) to
// stop and keep it, (false, nil) to poll again, (false, err) to give up.
//
// `spec_observed` gates every verdict, and it is the whole reason the wait after
// an Update is a wait at all. A PATCH bumps the object's generation, and until
// the platform has looked at that generation the projection still describes the
// PREVIOUS declaration: `phase` can read `Ready` and `source_applied` `true`
// for a credential minted against yesterday's target or yesterday's permission
// level. Settling on that would make the wait a no-op — the apply would
// succeed, state would claim `Ready`, and a `Collision` or `Failed` the new
// declaration runs into would never be reported at all. For the same reason a
// stale `Collision` or `Failed` must not abort the wait: the first projection
// worth believing is the first one published for the current generation.
// `spec_observed` is exactly `status.observedGeneration == metadata.generation`,
// and the reconciler stamps the generation it read onto every status it writes,
// so a phase for the current generation always arrives with it — the gate
// cannot deadlock on a platform that is making progress.
//
// A create has no previous generation to go stale: the object starts with no
// status at all, so `spec_observed` is false and `phase` reads `Pending`, which
// the old predicate would have polled through anyway. `Parked` still counts as
// settled — a connection on a sleeping environment is deliberately not applied,
// and waiting for it would be a guaranteed timeout — and `Collision` and
// `Failed`, once observed, still abort at once, both being states a retry
// cannot leave and both carrying the reason the user needs.
func airflowConnectionSettled(conn *hyperfluid.AirflowConnectionResponse) (bool, error) {
	if !conn.SpecObserved {
		return false, nil
	}
	switch conn.Phase {
	case airflowConnectionPhaseReady, airflowConnectionPhaseParked:
		return true, nil
	case airflowConnectionPhaseCollision:
		return false, fmt.Errorf(
			"the conn_id %q is already owned by an Airflow connection row the platform does not "+
				"manage%s, so this one was not applied; resolve the collision from the console or "+
				"with hfctl, which can authorize an explicit takeover",
			conn.ConnID, airflowConnectionCollisionSuffix(conn))
	case airflowConnectionPhaseFailed:
		return false, fmt.Errorf("the connection reported phase Failed: %s", airflowConnectionDetail(conn))
	default:
		return false, nil
	}
}

// airflowConnectionExistsDiagnostic explains a conn_id that is already held by
// a managed connection in this environment. Creating a second declaration of it
// does not fail server-side — the platform would allocate a suffixed id — so
// the honest answer is that this connection already exists and wants adopting.
func airflowConnectionExistsDiagnostic(connID, airflowID string, existing *hyperfluid.AirflowConnectionResponse) (summary, detail string) {
	kind := ""
	if existing != nil && existing.ConnectionType != "" {
		kind = " (a " + existing.ConnectionType + " connection, object " + existing.Name + ")"
	} else if existing != nil && existing.Name != "" {
		kind = " (object " + existing.Name + ")"
	}
	return "Airflow connection already exists",
		fmt.Sprintf("A managed connection with conn_id %q already exists in this Airflow environment%s.\n\n"+
			"Creating it again would not fail: the platform allocates the next free id — %q, %q and so "+
			"on — which would leave a second, credential-bearing connection under an id nothing "+
			"declared. Import the existing one instead:\n\n"+
			"    terraform import <this resource's address> %s/%s\n\n"+
			"or, if the two declarations are genuinely meant to be different connections, give this one "+
			"its own conn_id.",
			connID, kind, connID+"-1", connID+"-2", airflowID, connID)
}

// airflowConnectionRenamedDiagnostic reports a create that came back under a
// different conn_id than it asked for — the suffix the platform allocates when
// the id is taken. Reachable only by losing a race with a concurrent create,
// and never storable: the id is the resource's identity. `removalErr` is the
// result of giving the unwanted connection back, and it decides the middle
// paragraph: whether the user has anything left to clean up is the one thing
// this message must not get wrong.
func airflowConnectionRenamedDiagnostic(requested, allocated, name string, removalErr error) (summary, detail string) {
	outcome := fmt.Sprintf("%q is not the connection that was planned, so it has not been kept: the object %q it "+
		"was created as has been deleted and confirmed gone — which is what makes the credential minted "+
		"for it revoked, since the object's finalizer is what releases it. Nothing was written to state.",
		allocated, name)
	if removalErr != nil {
		outcome = fmt.Sprintf("%q is not the connection that was planned, but handing it back did not complete "+
			"(%s), so it may still be live as the object %q and may still hold a credential on its "+
			"target — the credential is released by that object's finalizer, so it is revoked only once "+
			"the object is gone. Check whether it is still there, in the console or with `hfctl airflow "+
			"connections list <environment>`, and remove it with `hfctl airflow connections delete "+
			"<environment> %s`. Nothing was written to state, so Terraform will not clean it up for you.",
			allocated, removalErr, name, allocated)
	}
	return "The platform allocated a different conn_id",
		fmt.Sprintf("This connection asked for conn_id %q, but the platform answered with %q: the id was "+
			"taken between the check for it and the create, so the next free one was allocated "+
			"instead.\n\n%s\n\n"+
			"Find out what already holds %q — another declaration, the console, or `hfctl` — then either "+
			"adopt it with `terraform import` or declare this connection under a different conn_id.",
			requested, allocated, outcome, requested)
}

func airflowConnectionCollisionSuffix(conn *hyperfluid.AirflowConnectionResponse) string {
	if conn.CollisionExistingConnectionType == nil || *conn.CollisionExistingConnectionType == "" {
		return ""
	}
	return " (a " + *conn.CollisionExistingConnectionType + " connection)"
}

// airflowConnectionDetail summarises why a connection is not applied: the first
// condition that is not satisfied, which is where the controller writes the
// reason. Falls back to a statement of what is known rather than to silence.
func airflowConnectionDetail(conn *hyperfluid.AirflowConnectionResponse) string {
	for _, c := range conn.Conditions {
		if c.Status == "True" {
			continue
		}
		parts := make([]string, 0, 3)
		if c.Type != "" {
			parts = append(parts, c.Type)
		}
		if c.Reason != nil && *c.Reason != "" {
			parts = append(parts, *c.Reason)
		}
		if c.Message != nil && *c.Message != "" {
			parts = append(parts, *c.Message)
		}
		if len(parts) > 0 {
			return strings.Join(parts, ": ")
		}
	}
	if !conn.SpecObserved {
		return "the platform has not observed this declaration yet"
	}
	return "no unsatisfied condition was reported"
}

// airflowConnectionToModel maps the API view into state. `permission_level`
// comes straight from the projection, which reports the pin and only the pin —
// absent when the user pinned nothing — so an unpinned connection stays
// unpinned in state and a value someone pinned elsewhere shows up as drift.
// What is actually in force is `resolved_permission_level` beside it.
func airflowConnectionToModel(ctx context.Context, airflowID string, conn *hyperfluid.AirflowConnectionResponse) (airflowConnectionModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	models := make([]airflowConnectionConditionModel, 0, len(conn.Conditions))
	for _, c := range conn.Conditions {
		models = append(models, airflowConnectionConditionModel{
			Type:    types.StringValue(c.Type),
			Status:  types.StringValue(c.Status),
			Reason:  optString(c.Reason),
			Message: optString(c.Message),
		})
	}
	conditions, d := types.ListValueFrom(ctx, airflowConnectionConditionType(), models)
	diags.Append(d...)

	return airflowConnectionModel{
		// The conn_id and not the object name: this string is what `terraform
		// import` takes, and a user reaching for an import id reaches for the
		// `id` Terraform printed. The object name stays available as `name`,
		// which is the field the API addresses a connection by.
		ID:                              types.StringValue(airflowID + "/" + conn.ConnID),
		Airflow:                         types.StringValue(airflowID),
		ConnID:                          types.StringValue(conn.ConnID),
		ManagedPostgresqlRef:            optString(conn.ManagedPostgresqlRef),
		BucketRef:                       optString(conn.BucketRef),
		TrinoRef:                        optString(conn.TrinoRef),
		Catalog:                         optString(conn.Catalog),
		PermissionLevel:                 optString(conn.PermissionLevel),
		Name:                            types.StringValue(conn.Name),
		ConnectionType:                  types.StringValue(conn.ConnectionType),
		ResolvedPermissionLevel:         types.StringValue(conn.ResolvedPermissionLevel),
		PermissionLevelApplies:          types.BoolValue(conn.PermissionLevelApplies),
		Phase:                           types.StringValue(conn.Phase),
		SpecObserved:                    types.BoolValue(conn.SpecObserved),
		SourceApplied:                   types.BoolValue(conn.SourceApplied != nil && *conn.SourceApplied),
		Collision:                       types.BoolValue(conn.Collision),
		CollisionExistingConnectionType: optString(conn.CollisionExistingConnectionType),
		Conditions:                      conditions,
	}, diags
}
