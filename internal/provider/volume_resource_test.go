// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"
	"time"

	"github.com/google/uuid"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// fakeVolume serves one volume, created by the first POST. It reports
// Provisioning once, then Available (or Attached while a machine holds it).
type fakeVolume struct {
	*fakeAPI
	vol           hyperfluid.VolumeResponse
	polls         int
	gone          bool
	attachedTo    string
	targets       fakeTargetList
	backupEnabled *bool
	backupTarget  *string
}

func newFakeVolume(t *testing.T) (*fakeVolume, *volumeResource) {
	f, pd := newFakeAPI(t)
	fv := &fakeVolume{fakeAPI: f}
	fv.targets.serve(f)
	off := false
	fv.backupEnabled = &off
	f.on("GET", `/harbors/[^/]+/volumes`, func(string, []byte) (int, any) {
		page := hyperfluid.VolumesPage{Data: []hyperfluid.VolumeResponse{}}
		if !fv.gone && fv.vol.Name != "" {
			page.Data = append(page.Data, fv.vol)
		}
		return 200, page
	})
	f.on("POST", `/harbors/[^/]+/volumes/crd`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[hyperfluid.CreateVolumeCrdRequestBody](t, raw)
		fv.vol = hyperfluid.VolumeResponse{
			ID: uuid.New(), HarborID: f.env, OrganizationID: f.org, Name: req.Name, SizeGib: req.SizeGib,
			Description: req.Description, Phase: hyperfluid.HfVolumePhaseProvisioning,
			CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		backend := "standard"
		if req.VolumeBackend != nil {
			backend = *req.VolumeBackend
		}
		fv.vol.EffectiveVolumeBackend = &hyperfluid.EffectiveVolumeBackend{ID: backend, DisplayName: backend}
		if req.VolumeBackup != nil {
			fv.backupEnabled, fv.backupTarget = &req.VolumeBackup.Enabled, fv.targets.slugOf(req.VolumeBackup.BackupTargetID)
		}
		return 201, fv.vol
	})
	f.on("GET", `/volumes/[^/]+`, func(string, []byte) (int, any) {
		if fv.gone {
			return 404, map[string]string{"message": "not found"}
		}
		fv.polls++
		if fv.polls > 1 {
			fv.vol.Phase, fv.vol.Attachment = hyperfluid.HfVolumePhaseAvailable, nil
			if fv.attachedTo != "" {
				fv.vol.Phase = hyperfluid.HfVolumePhaseAttached
				fv.vol.Attachment = &hyperfluid.VolumeAttachmentDto{VirtualMachineName: fv.attachedTo}
			}
			capacity, expandable := int64(fv.vol.SizeGib)<<30, true
			fv.vol.CapacityBytes, fv.vol.Expandable = &capacity, &expandable
		}
		single := fv.vol
		single.VolumeBackupEnabled, single.VolumeBackupTarget = fv.backupEnabled, fv.backupTarget
		return 200, single
	})
	f.on("PATCH", `/volumes/[^/]+/crd`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[hyperfluid.PatchVolumeCrdRequestBody](t, raw)
		if req.SizeGib != nil {
			fv.vol.SizeGib = nullableValue(req.SizeGib)
		}
		if req.Description != nil {
			fv.vol.Description = nullablePtr(req.Description)
			if nullableValue(req.Description) == "" {
				fv.vol.Description = nil
			}
		}
		if req.VolumeBackup != nil {
			fv.backupEnabled, fv.backupTarget = &nullablePtr(req.VolumeBackup).Enabled, fv.targets.slugOf(nullablePtr(req.VolumeBackup).BackupTargetID)
		}
		return 200, fv.vol
	})
	f.on("DELETE", `/volumes/[^/]+/crd`, func(string, []byte) (int, any) {
		if fv.attachedTo != "" {
			return 409, map[string]string{"message": "VolumeAttached: detach it first"}
		}
		fv.gone = true
		return 204, nil
	})
	return fv, &volumeResource{p: pd, interval: time.Millisecond}
}

func volumePlan(f *fakeAPI) volumeModel {
	return volumeModel{
		ID: types.StringUnknown(), Env: types.StringValue(f.env.String()), Name: types.StringValue("data"),
		SizeGib: types.Int64Value(20), VolumeBackend: types.StringUnknown(),
		VolumeBackup: types.ObjectUnknown(volumeBackupType.AttrTypes), Phase: types.StringUnknown(),
		CapacityBytes: types.Int64Unknown(), Expandable: types.BoolUnknown(), AttachedTo: types.StringUnknown(),
	}
}

func TestVolumeSchema(t *testing.T) {
	assertSchemaImplementation(t, NewVolumeResource())
	assertSchemaImplementation(t, NewSftpAccountResource())
	assertSchemaImplementation(t, NewSftpSettingsResource())
}

// Omitted settings stay out of the request and the platform's choices are read
// back; the create waits past Provisioning.
func TestVolumeCreateLeavesDefaultsToThePlatform(t *testing.T) {
	f, r := newFakeVolume(t)
	got, d := newLifecycle[volumeModel](t, r).create(volumePlan(f.fakeAPI))
	mustSucceed(t, d)

	body := f.calls("POST", `/volumes/crd`)[0].body
	for _, k := range []string{"volume_backend", "volume_backup", "description"} {
		if _, ok := body[k]; ok {
			t.Errorf("create body carries %q, which the config does not set: %v", k, body)
		}
	}
	if body["name"] != "data" || body["size_gib"] != float64(20) {
		t.Errorf("create body = %v", body)
	}
	if got.Phase.ValueString() != "Available" || got.VolumeBackend.ValueString() != "standard" ||
		got.CapacityBytes.ValueInt64() != 20<<30 || !got.Expandable.ValueBool() || !got.AttachedTo.IsNull() ||
		!got.VolumeBackup.Equal(backupChoice(false, "")) {
		t.Errorf("state = %+v", got)
	}
	if f.polls < 2 {
		t.Errorf("polled %d times, want the wait to pass Provisioning", f.polls)
	}
}

func TestVolumeCreateWithBackendAndBackup(t *testing.T) {
	f, r := newFakeVolume(t)
	target := f.targets.add()
	plan := volumePlan(f.fakeAPI)
	plan.VolumeBackend = types.StringValue("fast-nvme")
	plan.VolumeBackup = backupChoice(true, target)
	plan.Description = types.StringValue("scratch")
	got, d := newLifecycle[volumeModel](t, r).create(plan)
	mustSucceed(t, d)
	body := f.calls("POST", `/volumes/crd`)[0].body
	if body["volume_backend"] != "fast-nvme" || body["description"] != "scratch" {
		t.Errorf("create body = %v", body)
	}
	assertVolumeBackupBody(t, body, true, target)
	if got.VolumeBackend.ValueString() != "fast-nvme" || !got.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("state = %+v", got)
	}
}

// Growing sends only the size; a removed description is cleared; an unchanged
// backup choice is not re-sent.
func TestVolumeUpdate(t *testing.T) {
	f, r := newFakeVolume(t)
	l := newLifecycle[volumeModel](t, r)
	plan := volumePlan(f.fakeAPI)
	plan.Description = types.StringValue("scratch")
	created, d := l.create(plan)
	mustSucceed(t, d)

	next := created
	next.SizeGib = types.Int64Value(40)
	grown, d := l.update(next, created)
	mustSucceed(t, d)
	body := f.calls("PATCH", `/crd`)[0].body
	if body["size_gib"] != float64(40) || len(body) != 1 {
		t.Errorf("PATCH body = %v, want only the size", body)
	}
	if grown.SizeGib.ValueInt64() != 40 || grown.CapacityBytes.ValueInt64() != 40<<30 {
		t.Errorf("grown = %+v", grown)
	}

	next = grown
	next.Description = types.StringNull()
	next.VolumeBackup = backupChoice(true, "")
	updated, d := l.update(next, grown)
	mustSucceed(t, d)
	body = f.calls("PATCH", `/crd`)[1].body
	if body["description"] != "" {
		t.Errorf("PATCH body = %v, want the description cleared", body)
	}
	assertVolumeBackupBody(t, body, true, "")
	if !updated.Description.IsNull() || !updated.VolumeBackup.Equal(next.VolumeBackup) {
		t.Errorf("updated = %+v", updated)
	}
}

// A shrink is refused at plan time, unless the volume is replaced anyway.
func TestVolumeShrinkIsRefused(t *testing.T) {
	f, r := newFakeVolume(t)
	l := newLifecycle[volumeModel](t, r)
	created, d := l.create(volumePlan(f.fakeAPI))
	mustSucceed(t, d)
	modify := func(plan volumeModel) *fwresource.ModifyPlanResponse {
		resp := &fwresource.ModifyPlanResponse{Plan: l.plan(plan)}
		r.ModifyPlan(t.Context(), fwresource.ModifyPlanRequest{State: l.state(created), Plan: l.plan(plan), Config: l.config(plan)}, resp)
		return resp
	}
	next := created
	next.SizeGib = types.Int64Value(10)
	mustFail(t, modify(next).Diagnostics, "cannot shrink")

	next.Name = types.StringValue("data-small")
	mustSucceed(t, modify(next).Diagnostics)

	next = created
	next.SizeGib = types.Int64Value(30)
	mustSucceed(t, modify(next).Diagnostics)

	// A destroy plans nothing to check.
	resp := &fwresource.ModifyPlanResponse{}
	r.ModifyPlan(t.Context(), fwresource.ModifyPlanRequest{State: l.state(created), Plan: tfsdk.Plan{Schema: l.s, Raw: l.null()}}, resp)
	mustSucceed(t, resp.Diagnostics)
}

// An import recovers everything, the attachment included; a volume gone from
// the platform leaves the state.
func TestVolumeImportAttachedAndGone(t *testing.T) {
	f, r := newFakeVolume(t)
	l := newLifecycle[volumeModel](t, r)
	created, d := l.create(volumePlan(f.fakeAPI))
	mustSucceed(t, d)

	f.attachedTo = "web"
	imported, d := l.importAndRead(created.ID.ValueString())
	mustSucceed(t, d)
	if imported.Phase.ValueString() != "Attached" || imported.AttachedTo.ValueString() != "web" ||
		imported.Name.ValueString() != "data" || imported.SizeGib.ValueInt64() != 20 {
		t.Errorf("imported = %+v", imported)
	}
	// A volume a machine holds cannot be destroyed: the refusal is reported.
	mustFail(t, l.destroy(imported), "VolumeAttached")

	f.attachedTo = ""
	mustSucceed(t, l.destroy(imported))
	_, removed, d := l.read(imported)
	mustSucceed(t, d)
	if !removed {
		t.Error("a deleted volume stays in state")
	}
}

func TestVolumeFeatureDisabled(t *testing.T) {
	f, pd := newFakeAPI(t)
	f.on("POST", `/volumes/crd`, func(string, []byte) (int, any) { return 403, map[string]string{"message": vmFeatureDenied} })
	r := &volumeResource{p: pd, interval: time.Millisecond}
	_, d := newLifecycle[volumeModel](t, r).create(volumePlan(f))
	mustFail(t, d, "virtual_machines_enabled")
}

func TestVolumeDataSource(t *testing.T) {
	f, r := newFakeVolume(t)
	created, d := newLifecycle[volumeModel](t, r).create(volumePlan(f.fakeAPI))
	mustSucceed(t, d)

	cfg := volumeModel{
		Env: types.StringValue(f.env.String()), Name: types.StringValue("data"),
		VolumeBackup: types.ObjectNull(volumeBackupType.AttrTypes),
	}
	got, d := readDataSource(t, &volumeDataSource{p: r.p}, cfg)
	mustSucceed(t, d)
	if got.ID != created.ID || got.SizeGib.ValueInt64() != 20 || !got.VolumeBackup.Equal(backupChoice(false, "")) {
		t.Errorf("data source = %+v", got)
	}
	cfg.Name = types.StringValue("absent")
	_, d = readDataSource(t, &volumeDataSource{p: r.p}, cfg)
	mustFail(t, d, "no volume named absent")
}
