// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/client"
)

// fakeConsole is the slice of the console API a container app touches: enough to
// drive the resource's Create / Read / Update end to end and to see exactly what
// it sends.
type fakeConsole struct {
	t      *testing.T
	url    string
	org    uuid.UUID
	harbor uuid.UUID
	appID  uuid.UUID

	mu       sync.Mutex
	exists   bool
	deleted  bool
	meta     hyperfluid.ContainerAppResponse // display name, slug, description and tags
	noBody   bool                            // answer a create without the app's id, like an older console
	spec     hyperfluid.ContainerAppCrdSpecResponse
	version  int
	status   *hyperfluid.ImageSourceStatus // what a source resolves to; nil = not synced yet
	requests []fakeRequest

	noCommandOverride bool  // the organization lacks the command override feature
	autoscaledTo      int32 // replicas an autoscaler runs; 0 = what the spec asks

	declaredPorts *[]hyperfluid.ContainerAppPortInput // the spec's `ports`; nil = absent
	backupTargets []hyperfluid.BackupTargetResponse   // the environment's backup targets
	legacyPort    *int32                              // the spec's deprecated `port`
}

type fakeRequest struct {
	method, path string
	body         map[string]any
}

func newFakeConsole(t *testing.T) (*fakeConsole, *providerData) {
	t.Helper()
	f := &fakeConsole{t: t, org: uuid.New(), harbor: uuid.New(), appID: uuid.New()}
	f.meta = hyperfluid.ContainerAppResponse{Name: "orders-api", Slug: "orders-api", Tags: []string{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	api, err := client.New(srv.URL, srv.Client())
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return f, &providerData{API: api, OrgID: f.org.String()}
}

func (f *fakeConsole) record(method, path string, body []byte) map[string]any {
	var parsed map[string]any
	if len(body) > 0 {
		if err := json.Unmarshal(body, &parsed); err != nil {
			f.t.Errorf("%s %s: body is not JSON: %v", method, path, err)
		}
	}
	f.requests = append(f.requests, fakeRequest{method: method, path: path, body: parsed})
	return parsed
}

// calls returns the recorded requests whose path ends with suffix.
func (f *fakeConsole) calls(method, suffix string) []fakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeRequest
	for _, r := range f.requests {
		if r.method == method && strings.HasSuffix(r.path, suffix) {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeConsole) bump() {
	f.version++
	f.spec.ResourceVersion = strconv.Itoa(f.version)
}

func (f *fakeConsole) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	parsed := f.record(r.Method, r.URL.Path, body)
	reply := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		if v != nil {
			_ = json.NewEncoder(w).Encode(v)
		}
	}

	p := r.URL.Path
	switch {
	case r.Method == http.MethodDelete && strings.HasSuffix(p, "/crd"):
		f.deleted = true
		reply(204, nil)
	case r.Method == http.MethodGet && f.deleted:
		reply(404, map[string]string{"message": "container app not found"})
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/container-apps/crd"):
		var req hyperfluid.CreateContainerAppCrdRequestBody
		if err := json.Unmarshal(body, &req); err != nil {
			reply(400, map[string]string{"message": err.Error()})
			return
		}
		f.exists = true
		f.meta = hyperfluid.ContainerAppResponse{Name: req.Name, Slug: req.Name, Description: req.Description, Tags: []string{}}
		if req.Slug != nil {
			f.meta.Slug = *req.Slug
		}
		if req.Tags != nil {
			f.meta.Tags = req.Tags
		}
		f.spec = hyperfluid.ContainerAppCrdSpecResponse{
			Enabled: true, Replicas: 1,
			BucketRefs: []hyperfluid.BucketRefSpecResponse{}, CustomDomains: []hyperfluid.CustomDomainResponse{},
			Env: []hyperfluid.EnvVarSpecResponse{}, FileMounts: []hyperfluid.FileMountResponse{},
			ImagePullSecrets: []string{}, Persistence: []hyperfluid.PersistenceResponse{},
			Ports: []hyperfluid.ContainerAppPortResponse{}, SecretRefs: []hyperfluid.SecretRefSpecResponse{},
		}
		if req.ImageRepository != nil {
			f.spec.ImageRepository = *req.ImageRepository
		}
		if req.ImageTag != nil {
			f.spec.ImageTag = *req.ImageTag
		}
		if f.refuseCommandOverride(listPtr(req.Command), listPtr(req.Args), listPtr(req.InitContainers)) {
			reply(403, map[string]string{"message": commandOverrideRefusal})
			return
		}
		f.applyPorts(listPtr(req.Ports), req.Port, true)
		f.applyWorkload(listPtr(req.Env), listPtr(req.SecretRefs), listPtr(req.ImagePullSecrets), listPtr(req.Command), listPtr(req.Args), listPtr(req.InitContainers))
		f.spec.ResourceMode = hyperfluid.ResourceModeAdvisory
		f.applyScaling(listPtr(req.FileMounts), listPtr(req.CustomDomains), req.CustomResources, req.ResourceMode, req.Autoscaling, nil, req.Metrics, nil)
		if req.HealthCheckPath != nil {
			f.spec.HealthCheckPath, f.spec.HealthCheckPort = req.HealthCheckPath, req.HealthCheckPort
		}
		f.attach(req.ImageSource)
		f.spec.PortForward = req.PortForward
		f.applyVolumeBackup(req.VolumeBackup)
		f.bump()
		if f.noBody {
			reply(201, nil)
			return
		}
		reply(201, map[string]string{"id": f.appID.String(), "name": f.meta.Name, "slug": f.meta.Slug})
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/backup-targets"):
		reply(200, f.backupTargets)
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/container-apps"):
		reply(200, []hyperfluid.ContainerAppResponse{f.statusResponse()})
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/crd"):
		reply(200, f.spec)
	case r.Method == http.MethodGet:
		reply(200, f.statusResponse())
	case r.Method == http.MethodPatch && strings.HasSuffix(p, "/crd"):
		var req hyperfluid.PatchContainerAppCrdRequestBody
		if err := json.Unmarshal(body, &req); err != nil {
			reply(400, map[string]string{"message": err.Error()})
			return
		}
		if (req.ImageRepository != nil || req.ImageTag != nil) && f.spec.ImageSource != nil {
			reply(409, map[string]string{"message": "the image is managed by Git; detach the source to set it here"})
			return
		}
		if req.ResourceVersion != nil && nullableValue(req.ResourceVersion) != f.spec.ResourceVersion {
			reply(409, map[string]string{"message": "stale resource_version"})
			return
		}
		if f.refuseCommandOverride(nullablePtr(req.Command), nullablePtr(req.Args), nullablePtr(req.InitContainers)) {
			reply(403, map[string]string{"message": commandOverrideRefusal})
			return
		}
		f.applyWorkload(nullablePtr(req.Env), nullablePtr(req.SecretRefs), nullablePtr(req.ImagePullSecrets), nullablePtr(req.Command), nullablePtr(req.Args), nullablePtr(req.InitContainers))
		if (req.Autoscaling != nil && req.ClearAutoscaling != nil) || (req.Metrics != nil && req.ClearMetrics != nil) {
			reply(400, map[string]string{"message": "clear_* cannot be combined with the value it clears"})
			return
		}
		f.applyScaling(nullablePtr(req.FileMounts), nullablePtr(req.CustomDomains), nullablePtr(req.CustomResources), nullablePtr(req.ResourceMode), nullablePtr(req.Autoscaling),
			nullablePtr(req.ClearAutoscaling), nullablePtr(req.Metrics), nullablePtr(req.ClearMetrics))
		if req.ClearHealthCheck != nil && nullableValue(req.ClearHealthCheck) {
			if req.HealthCheckPath != nil || req.HealthCheckPort != nil {
				reply(400, map[string]string{"message": "clear_health_check cannot be combined with health_check_path or health_check_port"})
				return
			}
			f.spec.HealthCheckPath, f.spec.HealthCheckPort = nil, nil
		}
		if req.HealthCheckPath != nil {
			f.spec.HealthCheckPath = nullablePtr(req.HealthCheckPath)
			if req.HealthCheckPort != nil {
				f.spec.HealthCheckPort = nullablePtr(req.HealthCheckPort)
			}
		}
		if req.ImageRepository != nil {
			f.spec.ImageRepository = nullableValue(req.ImageRepository)
		}
		if req.ImageTag != nil {
			f.spec.ImageTag = nullableValue(req.ImageTag)
		}
		if req.Replicas != nil {
			f.spec.Replicas = nullableValue(req.Replicas)
		}
		f.applyPorts(nullablePtr(req.Ports), nullablePtr(req.Port), false)
		if req.PortForward != nil {
			f.spec.PortForward = nullablePtr(req.PortForward)
		}
		f.applyVolumeBackup(nullablePtr(req.VolumeBackup))
		if req.ImageSource != nil {
			f.attach(nullablePtr(req.ImageSource))
		}
		f.bump()
		reply(204, nil)
	case r.Method == http.MethodPatch:
		var req hyperfluid.PatchContainerAppRequestBody
		if err := json.Unmarshal(body, &req); err != nil {
			reply(400, map[string]string{"message": err.Error()})
			return
		}
		if req.Name != nil {
			f.meta.Name = nullableValue(req.Name)
		}
		if req.Description != nil {
			f.meta.Description = nullablePtr(req.Description)
			if strings.TrimSpace(nullableValue(req.Description)) == "" {
				f.meta.Description = nil
			}
		}
		if req.Tags != nil {
			f.meta.Tags = nullableValue(req.Tags)
		}
		reply(200, f.statusResponse())
	case r.Method == http.MethodPost && strings.HasSuffix(p, "/image-source/detach"):
		if f.spec.ImageSource == nil {
			reply(409, map[string]string{"message": "no Git source is attached"})
			return
		}
		f.spec.ImageSource, f.spec.ImageSourceStatus = nil, nil
		f.bump()
		reply(204, nil)
	default:
		f.t.Errorf("unexpected request %s %s (body %v)", r.Method, p, parsed)
		reply(404, map[string]string{"message": "unexpected"})
	}
}

// applyVolumeBackup replaces the app's backup choice, as the console does: the
// target is taken by id and reported by slug. An absent choice changes nothing.
func (f *fakeConsole) applyVolumeBackup(in *hyperfluid.VolumeBackupInput) {
	if in == nil {
		return
	}
	f.spec.VolumeBackupEnabled, f.spec.VolumeBackupTarget = &in.Enabled, nil
	for _, target := range f.backupTargets {
		if in.BackupTargetID != nil && target.ID == *in.BackupTargetID {
			f.spec.VolumeBackupTarget = &target.Slug
		}
	}
}

func (f *fakeConsole) attach(src *hyperfluid.ImageSource) {
	if src == nil {
		return
	}
	f.spec.ImageSource = src
	f.spec.ImageRepository, f.spec.ImageTag = "", ""
	f.spec.ImageSourceStatus = f.status
	if f.status != nil && f.status.Resolved != nil {
		f.spec.ImageRepository = f.status.Resolved.Repository
		if f.status.Resolved.Tag != nil {
			f.spec.ImageTag = *f.status.Resolved.Tag
		}
	}
	yes := true
	f.spec.AlertOnSyncFailure = &yes
}

// commandOverrideRefusal is the console's answer to a command override the
// organization may not set.
const commandOverrideRefusal = "Your organization does not have access to the container command override feature"

func (f *fakeConsole) refuseCommandOverride(command, args *[]string, ics *[]hyperfluid.InitContainerInput) bool {
	if !f.noCommandOverride {
		return false
	}
	set := func(s *[]string) bool { return s != nil && len(*s) > 0 }
	if set(command) || set(args) {
		return true
	}
	for _, ic := range deref(ics) {
		if set(listPtr(ic.Command)) || set(listPtr(ic.Args)) {
			return true
		}
	}
	return false
}

// applyWorkload follows the PATCH semantics of the workload lists: an absent
// one is kept, any other replaces what is there.
func (f *fakeConsole) applyWorkload(
	env *[]hyperfluid.EnvVarInput, refs *[]hyperfluid.SecretRefInput, pull, command, args *[]string,
	ics *[]hyperfluid.InitContainerInput,
) {
	if env != nil {
		f.spec.Env = []hyperfluid.EnvVarSpecResponse{}
		for _, e := range *env {
			f.spec.Env = append(f.spec.Env, hyperfluid.EnvVarSpecResponse(e))
		}
	}
	if refs != nil {
		f.spec.SecretRefs = []hyperfluid.SecretRefSpecResponse{}
		for _, r := range *refs {
			f.spec.SecretRefs = append(f.spec.SecretRefs, hyperfluid.SecretRefSpecResponse(r))
		}
	}
	if pull != nil {
		f.spec.ImagePullSecrets = *pull
	}
	if command != nil {
		f.spec.Command = listValue(command)
	}
	if args != nil {
		f.spec.Args = listValue(args)
	}
	if ics != nil {
		out := []hyperfluid.InitContainerResponse{}
		for _, ic := range *ics {
			out = append(out, hyperfluid.InitContainerResponse{
				Name: ic.Name, ImageRepository: ic.ImageRepository, ImageTag: ic.ImageTag,
				Command: orEmpty(listPtr(ic.Command)), Args: orEmpty(listPtr(ic.Args)),
				InheritEnv: ic.InheritEnv == nil || *ic.InheritEnv, MountPersistence: ic.MountPersistence == nil || *ic.MountPersistence,
			})
		}
		f.spec.InitContainers = out
	}
}

// applyPorts follows the console: a `ports` array, empty included, replaces
// the list. Without one, the deprecated `port` becomes the single `http` entry
// of an app that has no list yet (and is ignored once it has one), and a create
// with neither declares no port. The spec is then read back as the GET reports
// it, with the legacy single port folded in only for an app predating `ports`.
func (f *fakeConsole) applyPorts(ports *[]hyperfluid.ContainerAppPortInput, port *int32, create bool) {
	switch {
	case ports != nil:
		f.declaredPorts = ports
	case port != nil && (create || f.declaredPorts == nil):
		f.declaredPorts = &[]hyperfluid.ContainerAppPortInput{{
			Name: "http", ContainerPort: *port, Protocol: ptr(hyperfluid.PortProtocolTCP),
			AppProtocol: ptr(hyperfluid.AppProtocolHTTP), Primary: ptr(true),
		}}
	case create:
		f.declaredPorts = &[]hyperfluid.ContainerAppPortInput{}
	}
	if f.declaredPorts != nil {
		f.legacyPort = nil
	}
	f.spec.Ports = []hyperfluid.ContainerAppPortResponse{}
	f.spec.Port = nil
	if f.declaredPorts == nil {
		legacy := int32(8080)
		if f.legacyPort != nil {
			legacy = *f.legacyPort
		}
		f.spec.Ports = append(f.spec.Ports, hyperfluid.ContainerAppPortResponse{
			ContainerPort: legacy, Protocol: hyperfluid.PortProtocolTCP, AppProtocol: ptr(hyperfluid.AppProtocolHTTP), Primary: true,
		})
		f.spec.Port = &legacy
		return
	}
	for _, p := range *f.declaredPorts {
		out := hyperfluid.ContainerAppPortResponse{
			Name: ptr(p.Name), ContainerPort: p.ContainerPort, Protocol: hyperfluid.PortProtocolTCP,
			AppProtocol: p.AppProtocol, Primary: p.Primary != nil && *p.Primary,
		}
		if p.Protocol != nil {
			out.Protocol = *p.Protocol
		}
		if len(*f.declaredPorts) == 1 && p.AppProtocol != nil && p.Primary == nil {
			out.Primary = true
		}
		f.spec.Ports = append(f.spec.Ports, out)
		if out.Primary {
			f.spec.Port = &out.ContainerPort
		}
	}
	// The console keeps reporting a stale legacy port next to an empty list.
	if len(*f.declaredPorts) == 0 {
		f.spec.Port = f.legacyPort
	}
}

func orEmpty(s *[]string) []string {
	if s == nil {
		return []string{}
	}
	return *s
}

// applyScaling follows the PATCH semantics of sizing, scaling, domains and
// file mounts: absent keeps, a clear_* flag removes.
func (f *fakeConsole) applyScaling(
	mounts *[]hyperfluid.FileMountInput, domains *[]hyperfluid.CustomDomainInput, custom *hyperfluid.CustomResourceInput,
	mode *hyperfluid.ResourceMode, autoscaling *hyperfluid.AutoscalingSpec, clearAutoscaling *bool,
	metrics *hyperfluid.ContainerAppMetrics, clearMetrics *bool,
) {
	if mounts != nil {
		f.spec.FileMounts = []hyperfluid.FileMountResponse{}
		for _, m := range *mounts {
			raw, _ := json.Marshal(m.Source)
			var src hyperfluid.FileMountSourceResponse
			if err := json.Unmarshal(raw, &src); err != nil {
				f.t.Errorf("file mount source: %v", err)
			}
			f.spec.FileMounts = append(f.spec.FileMounts, hyperfluid.FileMountResponse{MountPath: m.MountPath, Mode: m.Mode, Source: src})
		}
	}
	if domains != nil {
		pending := "pendingVerification"
		f.spec.CustomDomains = []hyperfluid.CustomDomainResponse{}
		for _, d := range *domains {
			f.spec.CustomDomains = append(f.spec.CustomDomains, hyperfluid.CustomDomainResponse{
				Fqdn: d.Fqdn, TLSMode: string(d.TLSMode), TLSSecretName: d.TLSSecretName, State: &pending,
			})
		}
	}
	if custom != nil {
		bytes := custom.MemoryMib * 1024 * 1024
		f.spec.EntitlementCPUMillis, f.spec.MemoryRequestBytes = &custom.CPUMillis, &bytes
	}
	if mode != nil {
		f.spec.ResourceMode = *mode
	}
	if clearAutoscaling != nil && *clearAutoscaling {
		f.spec.Autoscaling = nil
	}
	if autoscaling != nil {
		f.spec.Autoscaling = autoscaling
	}
	if clearMetrics != nil && *clearMetrics {
		f.spec.Metrics = nil
	}
	if metrics != nil {
		f.spec.Metrics = metrics
	}
}

func (f *fakeConsole) statusResponse() hyperfluid.ContainerAppResponse {
	running := f.spec.Replicas
	if f.autoscaledTo != 0 && f.spec.Autoscaling != nil {
		running = f.autoscaledTo
	}
	return hyperfluid.ContainerAppResponse{
		ID: f.appID, HarborID: f.harbor, OrganizationID: f.org, Name: f.meta.Name, Slug: f.meta.Slug,
		Description: f.meta.Description, Tags: f.meta.Tags,
		DesiredReplicas: running, AvailableReplicas: running, UpdatedReadyReplicas: running,
		Replicas: f.spec.Replicas,
	}
}

func resolved() *hyperfluid.ImageSourceStatus {
	at, ref, rev, tag := "2026-10-08T10:00:00Z", "main", "4f9c2e1", "1.4.2"
	return &hyperfluid.ImageSourceStatus{
		Resolved:    &hyperfluid.ResolvedImage{Repository: "ghcr.io/acme/orders-api", Tag: &tag},
		ResolvedRef: &ref, Revision: &rev, LastSyncedAt: &at,
	}
}

// ── model helpers ─────────────────────────────────────────────────────────

func nullApp(f *fakeConsole) containerAppModel {
	return containerAppModel{
		ID: types.StringNull(), Env: types.StringValue(f.harbor.String()), Name: types.StringValue("orders-api"),
		DisplayName: types.StringNull(), Description: types.StringNull(), Tags: types.ListNull(types.StringType),
		ImageRepository: types.StringNull(), ImageTag: types.StringNull(), Port: types.Int64Null(),
		Replicas: types.Int64Null(), Enabled: types.BoolValue(true), ExposeToInternet: types.BoolValue(false),
		PortForward: types.BoolValue(false), VolumeBackup: types.ObjectNull(volumeBackupType.AttrTypes),
		ResourceTier: types.StringNull(), HealthCheckPath: types.StringNull(), HealthCheckPort: types.Int64Null(),
		ResourceVersion: types.StringNull(), CPURequest: types.StringNull(), CPULimit: types.StringNull(),
		MemoryRequest: types.StringNull(), MemoryLimit: types.StringNull(), Phase: types.StringNull(),
		Endpoint: types.StringNull(), DesiredReplicas: types.Int64Null(), AvailableReplicas: types.Int64Null(),
		Slug: types.StringNull(), Ports: types.ListNull(containerAppPortType()),
		ImageSource: nullImageSource(), ResolvedImage: types.StringNull(), ResolvedRef: types.StringNull(),
		Revision: types.StringNull(), LastSyncedAt: types.StringNull(), SyncError: types.StringNull(),
		EnvVars:          types.ListNull(containerAppEnvVarType()),
		ImagePullSecrets: types.ListNull(types.StringType), Command: types.ListNull(types.StringType),
		Args: types.ListNull(types.StringType), InitContainers: types.ListNull(containerAppInitContainerType()),
		FileMounts:      types.ListNull(containerAppFileMountType()),
		CustomResources: types.ObjectNull(containerAppCustomResourcesTypes()), ResourceMode: types.StringNull(),
		Autoscaling: types.ObjectNull(containerAppAutoscalingTypes()), Metrics: types.ObjectNull(containerAppMetricsTypes()),
		CustomDomains:        types.ListNull(containerAppCustomDomainType()),
		CustomDomainStatuses: types.ListNull(containerAppCustomDomainStatusType()),
		ImageDigest:          types.StringNull(), TagIsFloating: types.BoolNull(),
	}
}

func sourceModel(t *testing.T, edit func(*gitSourceModel)) types.Object {
	m := nullGitModel()
	m.Provider = types.StringValue("github")
	m.Repository = types.StringValue("acme/orders-api")
	m.Credential = types.StringValue("production/git/acme")
	if edit != nil {
		edit(&m)
	}
	return objectOf(t, m)
}

type appHarness struct {
	t *testing.T
	r *containerAppResource
	f *fakeConsole
}

func newHarness(t *testing.T) *appHarness {
	f, pd := newFakeConsole(t)
	r := &containerAppResource{p: pd}
	return &appHarness{t: t, r: r, f: f}
}

func (h *appHarness) schema() rschema.Schema {
	return resourceSchema(h.t, h.r).Schema
}

func (h *appHarness) empty() tfsdk.State {
	s := h.schema()
	return tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(h.t.Context()), nil)}
}

func (h *appHarness) plan(m containerAppModel) tfsdk.Plan {
	p := tfsdk.Plan{Schema: h.schema(), Raw: tftypes.NewValue(h.schema().Type().TerraformType(h.t.Context()), nil)}
	if d := p.Set(h.t.Context(), m); d.HasError() {
		h.t.Fatalf("plan: %v", d.Errors())
	}
	return p
}

func (h *appHarness) config(m containerAppModel) tfsdk.Config {
	p := h.plan(m)
	return tfsdk.Config(p)
}

func (h *appHarness) create(m containerAppModel) (containerAppModel, diag.Diagnostics) {
	resp := &fwresource.CreateResponse{State: h.empty()}
	h.r.Create(h.t.Context(), fwresource.CreateRequest{Plan: h.plan(m), Config: h.config(m)}, resp)
	return h.load(resp.State), resp.Diagnostics
}

func (h *appHarness) update(plan containerAppModel, state tfsdk.State) (containerAppModel, diag.Diagnostics) {
	resp := &fwresource.UpdateResponse{State: state}
	h.r.Update(h.t.Context(), fwresource.UpdateRequest{Plan: h.plan(plan), Config: h.config(plan), State: state}, resp)
	return h.load(resp.State), resp.Diagnostics
}

func (h *appHarness) load(s tfsdk.State) containerAppModel {
	var m containerAppModel
	if !s.Raw.IsNull() {
		if d := s.Get(h.t.Context(), &m); d.HasError() {
			h.t.Fatalf("state: %v", d.Errors())
		}
	}
	return m
}

func (h *appHarness) stateOf(m containerAppModel) tfsdk.State {
	s := h.empty()
	if d := s.Set(h.t.Context(), m); d.HasError() {
		h.t.Fatalf("state: %v", d.Errors())
	}
	return s
}

func noErrors(t *testing.T, d diag.Diagnostics) {
	t.Helper()
	if d.HasError() {
		t.Fatalf("diagnostics: %v", d.Errors())
	}
}

// ── scenarios ─────────────────────────────────────────────────────────────

// A created Git-sourced app sends only what the user wrote, leaves the literal
// image out of the request and out of state, and reports what the platform
// resolved through the computed attributes.
func TestContainerAppCreateWithGitSource(t *testing.T) {
	h := newHarness(t)
	h.f.status = resolved()

	plan := nullApp(h.f)
	plan.ImageSource = sourceModel(t, nil)
	got, d := h.create(plan)
	noErrors(t, d)

	creates := h.f.calls("POST", "/container-apps/crd")
	if len(creates) != 1 {
		t.Fatalf("creates = %d, want 1", len(creates))
	}
	body := creates[0].body
	for _, key := range []string{"image_repository", "image_tag", "alert_on_sync_failure"} {
		if _, ok := body[key]; ok {
			t.Errorf("create body carries %q, which the user did not set: %v", key, body)
		}
	}
	git, _ := body["image_source"].(map[string]any)["git"].(map[string]any)
	credential, _ := git["credential"].(map[string]any)
	if len(git) != 3 || git["provider"] != "github" || git["repository"] != "acme/orders-api" ||
		credential["name"] != "production/git/acme" {
		t.Errorf("image_source.git = %v, want only provider, repository and credential", git)
	}

	if !got.ImageRepository.IsNull() || !got.ImageTag.IsNull() {
		t.Errorf("the resolved image leaked into image_repository/image_tag: %v %v", got.ImageRepository, got.ImageTag)
	}
	if got.ResolvedImage.ValueString() != "ghcr.io/acme/orders-api:1.4.2" ||
		got.ResolvedRef.ValueString() != "main" || got.Revision.ValueString() != "4f9c2e1" ||
		got.LastSyncedAt.ValueString() != "2026-10-08T10:00:00Z" || !got.SyncError.IsNull() {
		t.Errorf("computed status = %v %v %v %v %v", got.ResolvedImage, got.ResolvedRef, got.Revision, got.LastSyncedAt, got.SyncError)
	}
	// What was planned is what is stored: nothing the user left out came back
	// filled in (the API reports the alert as on, which is the default).
	if !got.ImageSource.Equal(plan.ImageSource) {
		t.Errorf("image_source = %v, want %v", got.ImageSource, plan.ImageSource)
	}
}

// A first check that fails leaves the app created, with the reason in state and a
// warning, instead of failing the apply and orphaning the app.
func TestContainerAppCreateWithFailingSource(t *testing.T) {
	h := newHarness(t)
	msg := "401 Unauthorized"
	h.f.status = &hyperfluid.ImageSourceStatus{Error: &msg}

	plan := nullApp(h.f)
	plan.ImageSource = sourceModel(t, nil)
	got, d := h.create(plan)
	noErrors(t, d)

	if len(d.Warnings()) == 0 {
		t.Error("a failing first check must be surfaced as a warning")
	}
	if got.ID.IsNull() || got.SyncError.ValueString() != msg || !got.ResolvedImage.IsNull() {
		t.Errorf("state = id %v, sync_error %v, resolved_image %v", got.ID, got.SyncError, got.ResolvedImage)
	}
}

func TestContainerAppCreateWithLiteralImageIsUnchanged(t *testing.T) {
	h := newHarness(t)
	plan := nullApp(h.f)
	plan.ImageRepository = types.StringValue("nginx")
	plan.ImageTag = types.StringValue("1.27")
	got, d := h.create(plan)
	noErrors(t, d)

	body := h.f.calls("POST", "/container-apps/crd")[0].body
	if body["image_repository"] != "nginx" || body["image_tag"] != "1.27" {
		t.Errorf("create body = %v", body)
	}
	if _, ok := body["image_source"]; ok {
		t.Errorf("a literal image must not send image_source: %v", body)
	}
	if got.ImageRepository.ValueString() != "nginx" || got.ImageTag.ValueString() != "1.27" ||
		!got.ImageSource.IsNull() || !got.ResolvedImage.IsNull() {
		t.Errorf("state = %v %v %v %v", got.ImageRepository, got.ImageTag, got.ImageSource, got.ResolvedImage)
	}
}

func TestContainerAppUpdateEditsTheSource(t *testing.T) {
	h := newHarness(t)
	h.f.status = resolved()
	plan := nullApp(h.f)
	plan.ImageSource = sourceModel(t, nil)
	created, d := h.create(plan)
	noErrors(t, d)

	// Same source, another setting: the source is not re-sent.
	next := created
	next.Replicas = types.Int64Value(2)
	updated, d := h.update(next, h.stateOf(created))
	noErrors(t, d)
	patch := h.f.calls("PATCH", "/crd")[0].body
	for _, key := range []string{"image_source", "image_repository", "image_tag", "alert_on_sync_failure"} {
		if _, ok := patch[key]; ok {
			t.Errorf("an unrelated update sent %q: %v", key, patch)
		}
	}

	// A new branch: the source is replaced as a whole, the literal image never sent.
	next = updated
	next.ImageSource = sourceModel(t, func(m *gitSourceModel) { m.Branch = types.StringValue("release") })
	updated, d = h.update(next, h.stateOf(updated))
	noErrors(t, d)
	patch = h.f.calls("PATCH", "/crd")[1].body
	git, _ := patch["image_source"].(map[string]any)["git"].(map[string]any)
	ref, _ := git["ref"].(map[string]any)
	if ref["type"] != "Branch" || ref["name"] != "release" {
		t.Errorf("image_source.git.ref = %v", ref)
	}
	if _, ok := patch["image_repository"]; ok {
		t.Errorf("the literal image was sent next to a source: %v", patch)
	}
	if !updated.ImageSource.Equal(next.ImageSource) {
		t.Errorf("image_source = %v, want %v", updated.ImageSource, next.ImageSource)
	}
}

func TestContainerAppUpdateDropsAnExplicitAlertSetting(t *testing.T) {
	h := newHarness(t)
	h.f.status = resolved()
	off := sourceModel(t, func(m *gitSourceModel) { m.AlertOnSyncFailure = types.BoolValue(false) })
	plan := nullApp(h.f)
	plan.ImageSource = off
	created, d := h.create(plan)
	noErrors(t, d)
	if v := h.f.calls("POST", "/container-apps/crd")[0].body["alert_on_sync_failure"]; v != false {
		t.Errorf("alert_on_sync_failure = %v, want false", v)
	}

	// The setting is removed from the config: the platform default (on) is
	// restored explicitly, since an omitted field would leave it as it was.
	next := created
	next.ImageSource = sourceModel(t, nil)
	_, d = h.update(next, h.stateOf(created))
	noErrors(t, d)
	patch := h.f.calls("PATCH", "/crd")[0].body
	if patch["alert_on_sync_failure"] != true {
		t.Errorf("PATCH = %v, want alert_on_sync_failure=true", patch)
	}
}

func TestContainerAppUpdateAttachesASource(t *testing.T) {
	h := newHarness(t)
	plan := nullApp(h.f)
	plan.ImageRepository = types.StringValue("nginx")
	plan.ImageTag = types.StringValue("1.27")
	created, d := h.create(plan)
	noErrors(t, d)

	h.f.status = resolved()
	next := created
	next.ImageRepository, next.ImageTag = types.StringNull(), types.StringNull()
	next.ImageSource = sourceModel(t, nil)
	got, d := h.update(next, h.stateOf(created))
	noErrors(t, d)

	patch := h.f.calls("PATCH", "/crd")[0].body
	if _, ok := patch["image_source"]; !ok {
		t.Errorf("PATCH = %v, want image_source", patch)
	}
	if _, ok := patch["image_repository"]; ok {
		t.Errorf("PATCH = %v, must not carry the literal image", patch)
	}
	if got.ResolvedImage.ValueString() != "ghcr.io/acme/orders-api:1.4.2" || !got.ImageRepository.IsNull() {
		t.Errorf("state = %v / %v", got.ResolvedImage, got.ImageRepository)
	}
}

// Removing the block detaches the source first (the platform refuses image
// fields while one is attached), then applies the literal image on the new
// spec generation.
func TestContainerAppUpdateDetachesTheSource(t *testing.T) {
	h := newHarness(t)
	h.f.status = resolved()
	plan := nullApp(h.f)
	plan.ImageSource = sourceModel(t, nil)
	created, d := h.create(plan)
	noErrors(t, d)

	next := created
	next.ImageSource = nullImageSource()
	next.ImageRepository = types.StringValue("ghcr.io/acme/orders-api")
	next.ImageTag = types.StringValue("1.5.0")
	got, d := h.update(next, h.stateOf(created))
	noErrors(t, d)

	if n := len(h.f.calls("POST", "/image-source/detach")); n != 1 {
		t.Fatalf("detach calls = %d, want 1", n)
	}
	patch := h.f.calls("PATCH", "/crd")[0].body
	if patch["image_repository"] != "ghcr.io/acme/orders-api" || patch["image_tag"] != "1.5.0" {
		t.Errorf("PATCH = %v", patch)
	}
	if _, ok := patch["image_source"]; ok {
		t.Errorf("PATCH = %v, must not carry a source", patch)
	}
	if got.ImageRepository.ValueString() != "ghcr.io/acme/orders-api" || got.ImageTag.ValueString() != "1.5.0" ||
		!got.ImageSource.IsNull() || !got.ResolvedImage.IsNull() {
		t.Errorf("state = %v %v %v %v", got.ImageRepository, got.ImageTag, got.ImageSource, got.ResolvedImage)
	}
}

// Import has no prior block to keep the user's spelling from: what the platform
// stores is what the state gets, with the default alert left null.
func TestContainerAppReadOfAnImportedGitApp(t *testing.T) {
	h := newHarness(t)
	h.f.status = resolved()
	plan := nullApp(h.f)
	plan.ImageSource = sourceModel(t, func(m *gitSourceModel) { m.Branch = types.StringValue("main") })
	created, d := h.create(plan)
	noErrors(t, d)

	imported, err := h.r.readState(t.Context(), created.ID.ValueString(), importedApp())
	if err != nil {
		t.Fatalf("readState: %v", err)
	}
	if !imported.ImageSource.Equal(created.ImageSource) {
		t.Errorf("imported image_source = %v, want %v", imported.ImageSource, created.ImageSource)
	}
	if imported.ResolvedImage != created.ResolvedImage || !imported.ImageRepository.IsNull() {
		t.Errorf("imported = %v / %v", imported.ResolvedImage, imported.ImageRepository)
	}
}
