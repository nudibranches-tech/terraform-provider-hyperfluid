// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

// fakeTargetList is the environment's backup targets, as a fake console
// lists them: a write names one by id, a read reports it by slug.
type fakeTargetList []console.BackupTargetResponse

func (b *fakeTargetList) serve(f *fakeAPI) {
	f.on("GET", `/harbors/[^/]+/backup-targets`, func(string, []byte) (int, any) {
		return 200, append([]console.BackupTargetResponse{}, *b...)
	})
}

// add declares a ready target, slug `offsite`, and returns its id.
func (b *fakeTargetList) add() string {
	id := uuid.New()
	*b = append(*b, console.BackupTargetResponse{Id: id, Name: "Offsite", Slug: "offsite", Phase: "Ready", Tags: []string{}})
	return id.String()
}

func (b fakeTargetList) slugOf(id *uuid.UUID) *string {
	for _, target := range b {
		if id != nil && target.Id == *id {
			return &target.Slug
		}
	}
	return nil
}

// backupChoice is a configured `volume_backup`; an empty target leaves the
// restore points to the platform.
func backupChoice(enabled bool, targetID string) types.Object {
	target := types.StringNull()
	if targetID != "" {
		target = types.StringValue(targetID)
	}
	return types.ObjectValueMust(volumeBackupType.AttrTypes, map[string]attr.Value{
		"enabled": types.BoolValue(enabled), "backup_target_id": target,
	})
}

func assertVolumeBackupBody(t *testing.T, body map[string]any, enabled bool, targetID string) {
	t.Helper()
	got, ok := body["volume_backup"].(map[string]any)
	if !ok {
		t.Fatalf("body carries no volume_backup: %v", body)
	}
	if got["enabled"] != enabled {
		t.Errorf("volume_backup.enabled = %v, want %v", got["enabled"], enabled)
	}
	if id, has := got["backup_target_id"]; (targetID == "") == has || (has && id != targetID) {
		t.Errorf("volume_backup.backup_target_id = %v, want %q", id, targetID)
	}
}

// The opt-in is never written when off, reads back from the spec, and an update
// sends it only when it changes, `false` included.
func TestKeyValueCachePortForward(t *testing.T) {
	f, r := fakeCaches(t)
	l := newLifecycle[keyValueCacheModel](t, r)
	plan := cachePlan(f)
	plan.PortForward = types.BoolValue(false)
	created, d := l.create(plan)
	mustSucceed(t, d)
	if _, ok := f.calls("POST", `/crd`)[0].body["port_forward"]; ok {
		t.Error("create writes a port_forward the configuration leaves off")
	}
	if created.PortForward.ValueBool() || created.PortForwardAllowed.IsNull() {
		t.Errorf("created = %v / %v", created.PortForward, created.PortForwardAllowed)
	}

	next := created
	next.PortForward = types.BoolValue(true)
	on, d := l.update(next, created)
	mustSucceed(t, d)
	if f.calls("PATCH", `/crd`)[0].body["port_forward"] != true || !on.PortForward.ValueBool() {
		t.Errorf("PATCH body = %v, state = %v", f.calls("PATCH", `/crd`)[0].body, on.PortForward)
	}

	next = on
	next.Description = types.StringValue("sessions")
	same, d := l.update(next, on)
	mustSucceed(t, d)
	if _, ok := f.calls("PATCH", `/crd`)[1].body["port_forward"]; ok {
		t.Error("an unchanged port_forward was re-sent")
	}

	next = same
	next.PortForward = types.BoolValue(false)
	off, d := l.update(next, same)
	mustSucceed(t, d)
	if f.calls("PATCH", `/crd`)[2].body["port_forward"] != false || off.PortForward.ValueBool() {
		t.Errorf("PATCH body = %v, state = %v", f.calls("PATCH", `/crd`)[2].body, off.PortForward)
	}
}

func TestKeyValueCacheCreateWithPortForward(t *testing.T) {
	f, r := fakeCaches(t)
	plan := cachePlan(f)
	plan.PortForward = types.BoolValue(true)
	got, d := newLifecycle[keyValueCacheModel](t, r).create(plan)
	mustSucceed(t, d)
	if f.calls("POST", `/crd`)[0].body["port_forward"] != true || !got.PortForward.ValueBool() {
		t.Errorf("create body = %v, state = %v", f.calls("POST", `/crd`)[0].body, got.PortForward)
	}
}

func TestManagedPostgresqlPortForward(t *testing.T) {
	f, r := fakeDatabases(t)
	l := newLifecycle[managedPostgresqlModel](t, r)
	plan := databasePlan(f)
	plan.PortForward = types.BoolValue(true)
	created, d := l.create(plan)
	mustSucceed(t, d)
	if f.calls("POST", `/crd`)[0].body["port_forward"] != true || !created.PortForward.ValueBool() {
		t.Errorf("create body = %v, state = %v", f.calls("POST", `/crd`)[0].body, created.PortForward)
	}

	next := created
	next.PortForward = types.BoolValue(false)
	off, d := l.update(next, created)
	mustSucceed(t, d)
	if f.calls("PATCH", `/crd`)[0].body["port_forward"] != false || off.PortForward.ValueBool() {
		t.Errorf("PATCH body = %v, state = %v", f.calls("PATCH", `/crd`)[0].body, off.PortForward)
	}

	next = off
	next.Description = types.StringValue("orders")
	_, d = l.update(next, off)
	mustSucceed(t, d)
	if _, ok := f.calls("PATCH", `/crd`)[1].body["port_forward"]; ok {
		t.Error("an unchanged port_forward was re-sent")
	}
}

// A dock created without the block leaves the choice to the platform and reads
// it back; a configured choice is sent whole, and only when it changes.
func TestComputeDockVolumeBackup(t *testing.T) {
	f, r := newFakeComputeDock(t)
	target := f.targets.add()
	l := newLifecycle[computeDockModel](t, r)

	created, d := l.create(computeDockPlan(f.fakeAPI))
	mustSucceed(t, d)
	if _, ok := f.calls("POST", `/compute-docks/crd`)[0].body["volume_backup"]; ok {
		t.Error("create sends a volume_backup the configuration does not set")
	}
	if !created.VolumeBackup.Equal(backupChoice(false, "")) {
		t.Errorf("volume_backup = %v, want the platform's choice read back", created.VolumeBackup)
	}

	next := created
	next.VolumeBackup = backupChoice(true, target)
	on, d := l.update(next, created)
	mustSucceed(t, d)
	assertVolumeBackupBody(t, f.calls("PATCH", `/crd`)[0].body, true, target)
	if !on.VolumeBackup.Equal(next.VolumeBackup) {
		t.Errorf("volume_backup = %v, want %v", on.VolumeBackup, next.VolumeBackup)
	}

	next = on
	next.Description = types.StringValue("batch")
	same, d := l.update(next, on)
	mustSucceed(t, d)
	if _, ok := f.calls("PATCH", `/crd`)[1].body["volume_backup"]; ok {
		t.Error("an unchanged volume_backup was re-sent")
	}

	// Dropping the target moves the points back to the platform's placement.
	next = same
	next.VolumeBackup = backupChoice(true, "")
	moved, d := l.update(next, same)
	mustSucceed(t, d)
	assertVolumeBackupBody(t, f.calls("PATCH", `/crd`)[2].body, true, "")
	if !moved.VolumeBackup.Equal(next.VolumeBackup) {
		t.Errorf("volume_backup = %v, want %v", moved.VolumeBackup, next.VolumeBackup)
	}
}

func TestComputeDockCreateWithVolumeBackup(t *testing.T) {
	f, r := newFakeComputeDock(t)
	target := f.targets.add()
	plan := computeDockPlan(f.fakeAPI)
	plan.VolumeBackup = backupChoice(true, target)
	got, d := newLifecycle[computeDockModel](t, r).create(plan)
	mustSucceed(t, d)
	assertVolumeBackupBody(t, f.calls("POST", `/compute-docks/crd`)[0].body, true, target)
	if !got.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("volume_backup = %v, want %v", got.VolumeBackup, plan.VolumeBackup)
	}
}

// The root disk's backend, the opt-in and the backup choice reach the create
// request; the backend, which no read reports, is carried through reads.
func TestVirtualMachineCreateWithBackendPortForwardAndBackup(t *testing.T) {
	f, r := newFakeVirtualMachine(t)
	target := f.targets.add()
	l := newLifecycle[virtualMachineModel](t, r)
	plan := virtualMachinePlan(f.fakeAPI)
	plan.RootDiskVolumeBackend = types.StringValue("fast-nvme")
	plan.PortForward = types.BoolValue(true)
	plan.VolumeBackup = backupChoice(true, target)
	created, d := l.create(plan)
	mustSucceed(t, d)

	body := f.calls("POST", `/virtual-machines/crd`)[0].body
	if body["root_disk_volume_backend"] != "fast-nvme" || body["port_forward"] != true {
		t.Errorf("create body = %v", body)
	}
	assertVolumeBackupBody(t, body, true, target)
	if created.RootDiskVolumeBackend.ValueString() != "fast-nvme" || !created.PortForward.ValueBool() ||
		!created.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("created = %+v", created)
	}

	read, _, d := l.read(created)
	mustSucceed(t, d)
	if read.RootDiskVolumeBackend.ValueString() != "fast-nvme" || !read.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("read = %+v", read)
	}
}

// Nothing is sent for what the configuration leaves out, and the platform's
// backup choice is read back. An import recovers the choice, not the backend.
func TestVirtualMachineDefaultsAndImport(t *testing.T) {
	f, r := newFakeVirtualMachine(t)
	l := newLifecycle[virtualMachineModel](t, r)
	created, d := l.create(virtualMachinePlan(f.fakeAPI))
	mustSucceed(t, d)
	body := f.calls("POST", `/virtual-machines/crd`)[0].body
	for _, k := range []string{"root_disk_volume_backend", "port_forward", "volume_backup"} {
		if _, ok := body[k]; ok {
			t.Errorf("create body carries %q, which the config does not set: %v", k, body)
		}
	}
	if !created.RootDiskVolumeBackend.IsNull() || created.PortForward.ValueBool() || !created.VolumeBackup.Equal(backupChoice(false, "")) {
		t.Errorf("created = %+v", created)
	}

	on := true
	f.backupEnabled = &on
	imported, d := l.importAndRead(created.ID.ValueString())
	mustSucceed(t, d)
	if !imported.RootDiskVolumeBackend.IsNull() || !imported.VolumeBackup.Equal(backupChoice(true, "")) {
		t.Errorf("imported = %+v", imported)
	}
}

func TestVirtualMachineUpdatePortForwardAndBackup(t *testing.T) {
	f, r := newFakeVirtualMachine(t)
	target := f.targets.add()
	l := newLifecycle[virtualMachineModel](t, r)
	created, d := l.create(virtualMachinePlan(f.fakeAPI))
	mustSucceed(t, d)

	next := created
	next.PortForward = types.BoolValue(true)
	next.VolumeBackup = backupChoice(true, target)
	updated, d := l.update(next, created)
	mustSucceed(t, d)
	body := f.calls("PATCH", `/crd`)[0].body
	if body["port_forward"] != true {
		t.Errorf("PATCH body = %v", body)
	}
	assertVolumeBackupBody(t, body, true, target)
	if !updated.PortForward.ValueBool() || !updated.VolumeBackup.Equal(next.VolumeBackup) {
		t.Errorf("updated = %+v", updated)
	}

	next = updated
	next.Description = types.StringValue("front end")
	_, d = l.update(next, updated)
	mustSucceed(t, d)
	body = f.calls("PATCH", `/crd`)[1].body
	if _, ok := body["port_forward"]; ok {
		t.Error("an unchanged port_forward was re-sent")
	}
	if _, ok := body["volume_backup"]; ok {
		t.Error("an unchanged volume_backup was re-sent")
	}
}

// A read that does not tell the choice keeps the prior one; a target that no
// longer exists reads as no target, so a configured id plans a change.
func TestVirtualMachineVolumeBackupReadEdges(t *testing.T) {
	f, r := newFakeVirtualMachine(t)
	target := f.targets.add()
	l := newLifecycle[virtualMachineModel](t, r)
	plan := virtualMachinePlan(f.fakeAPI)
	plan.VolumeBackup = backupChoice(true, target)
	created, d := l.create(plan)
	mustSucceed(t, d)

	f.backupEnabled = nil
	kept, _, d := l.read(created)
	mustSucceed(t, d)
	if !kept.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("volume_backup = %v, want the prior choice kept", kept.VolumeBackup)
	}

	on := true
	f.backupEnabled = &on
	f.targets = nil
	gone, _, d := l.read(created)
	mustSucceed(t, d)
	if !gone.VolumeBackup.Equal(backupChoice(true, "")) {
		t.Errorf("volume_backup = %v, want no target", gone.VolumeBackup)
	}
}

// A replacement is planned for a changed backend, never for one adopted from a
// state that did not record it.
func TestVirtualMachineReplacedByRootDiskBackend(t *testing.T) {
	state := virtualMachineModel{RootDiskVolumeBackend: types.StringNull()}
	plan := virtualMachineModel{RootDiskVolumeBackend: types.StringValue("fast-nvme")}
	if virtualMachineReplaced(plan, state) {
		t.Error("adopting a backend after an import replaces the virtual machine")
	}
	state.RootDiskVolumeBackend = types.StringValue("standard")
	if !virtualMachineReplaced(plan, state) {
		t.Error("a changed backend does not replace the virtual machine")
	}
}

func TestContainerAppPortForwardAndVolumeBackup(t *testing.T) {
	h := newHarness(t)
	id := uuid.New()
	h.f.backupTargets = []console.BackupTargetResponse{{Id: id, Name: "Offsite", Slug: "offsite", Phase: "Ready", Tags: []string{}}}

	plan := literalApp(h.f)
	plan.VolumeBackup = types.ObjectUnknown(volumeBackupType.AttrTypes)
	created, d := h.create(plan)
	noErrors(t, d)
	body := h.f.calls("POST", "/container-apps/crd")[0].body
	for _, k := range []string{"port_forward", "volume_backup"} {
		if _, ok := body[k]; ok {
			t.Errorf("create body carries %q, which the config does not set: %v", k, body)
		}
	}
	// This console reports no backup choice for the app, so none is recorded.
	if created.PortForward.ValueBool() || !created.VolumeBackup.IsNull() {
		t.Errorf("created = %v / %v", created.PortForward, created.VolumeBackup)
	}

	next := created
	next.PortForward = types.BoolValue(true)
	next.VolumeBackup = backupChoice(true, id.String())
	updated, d := h.update(next, h.stateOf(created))
	noErrors(t, d)
	body = h.f.calls("PATCH", "/crd")[0].body
	if body["port_forward"] != true {
		t.Errorf("PATCH body = %v", body)
	}
	assertVolumeBackupBody(t, body, true, id.String())
	if !updated.PortForward.ValueBool() || !updated.VolumeBackup.Equal(next.VolumeBackup) {
		t.Errorf("updated = %v / %v", updated.PortForward, updated.VolumeBackup)
	}

	next = updated
	next.Replicas = types.Int64Value(2)
	_, d = h.update(next, h.stateOf(updated))
	noErrors(t, d)
	body = h.f.calls("PATCH", "/crd")[1].body
	if _, ok := body["port_forward"]; ok {
		t.Error("an unchanged port_forward was re-sent")
	}
	if _, ok := body["volume_backup"]; ok {
		t.Error("an unchanged volume_backup was re-sent")
	}
}

func TestContainerAppCreateWithPortForwardAndVolumeBackup(t *testing.T) {
	h := newHarness(t)
	plan := literalApp(h.f)
	plan.PortForward = types.BoolValue(true)
	plan.VolumeBackup = backupChoice(false, "")
	got, d := h.create(plan)
	noErrors(t, d)
	body := h.f.calls("POST", "/container-apps/crd")[0].body
	if body["port_forward"] != true {
		t.Errorf("create body = %v", body)
	}
	assertVolumeBackupBody(t, body, false, "")
	if !got.PortForward.ValueBool() || !got.VolumeBackup.Equal(plan.VolumeBackup) {
		t.Errorf("created = %v / %v", got.PortForward, got.VolumeBackup)
	}
}
