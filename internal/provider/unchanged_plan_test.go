// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// TestNestedChoiceOfThePlatformPlansNoChange applies a configuration that leaves
// a nested attribute out, lets the platform report a value for it, and expects
// the next plan to be empty: Terraform proposes to remove that value.
func TestNestedChoiceOfThePlatformPlansNoChange(t *testing.T) {
	cases := map[string]func(t *testing.T) (d *tfDriver, config map[string]any, report func()){
		"container_app volume_backup": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, pd := newFakeConsole(t)
			off := false
			return newDriver(t, pd, "hyperfluid_container_app"), map[string]any{
				"env": f.harbor.String(), "slug": "orders-api", "image_repository": "nginx", "image_tag": "1.27",
				"ports": []any{
					map[string]any{"name": "http", "port": 8080, "protocol": "HTTP", "primary": true},
					map[string]any{"name": "metrics", "port": 9090, "protocol": "TCP"},
				},
			}, func() { f.spec.VolumeBackupEnabled = &off }
		},
		"container_app ports from port": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, pd := newFakeConsole(t)
			return newDriver(t, pd, "hyperfluid_container_app"), map[string]any{
				"env": f.harbor.String(), "slug": "orders-api", "image_repository": "nginx", "image_tag": "1.27", "port": 8080,
			}, nil
		},
		"volume volume_backup": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, r := newFakeVolume(t)
			return newDriver(t, r.p, "hyperfluid_volume"), map[string]any{"env": f.env.String(), "name": "data", "size_gib": 10}, nil
		},
		"virtual_machine volume_backup": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, r := newFakeVirtualMachine(t)
			return newDriver(t, r.p, "hyperfluid_virtual_machine"), map[string]any{
				"env": f.env.String(), "name": "vm", "cpu": "2", "memory": "4Gi", "disk": "40Gi",
				"image_source_ref": "platform", "image_key": "debian.qcow2",
			}, nil
		},
		"compute_dock volume_backup": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, r := newFakeComputeDock(t)
			return newDriver(t, r.p, "hyperfluid_compute_dock"), map[string]any{
				"env": f.env.String(), "name": "hpc",
				"partitions": []any{map[string]any{"name": "cpu", "cpu": "2", "memory": "4Gi", "node_max": 2}},
			}, nil
		},
		"nextflow storage": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, r := newFakeNextflow(t)
			size := "50Gi"
			return newDriver(t, r.p, "hyperfluid_nextflow"), map[string]any{"env": f.env.String(), "name": "flows"},
				func() { f.crd.Storage = &hyperfluid.NextflowStorageRequest{Size: &size} }
		},
		"agent mail": func(t *testing.T) (*tfDriver, map[string]any, func()) {
			f, r := newFakeAgent(t)
			sender := "Orders assistant"
			return newDriver(t, r.p, "hyperfluid_agent"), map[string]any{
				"env": f.env.String(), "name": "ops",
				"inference": map[string]any{"provider": "sapience", "model": "sapience:shared/qwen"},
			}, func() { f.agent.Mail = &hyperfluid.AiAgentMailDto{DisplayName: &sender} }
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, attrs, report := setup(t)
			config := d.config(attrs)
			state := d.mustApply(tfState{value: value(d.typ, nil)}, config)
			if report != nil {
				report()
			}
			state = d.refresh(state)
			if p := d.plan(state, config); p.err != nil || !p.noop(state) {
				t.Errorf("a second plan changes something: err=%v\nplanned %v\nstate   %v", p.err, p.planned, state.value)
			}
		})
	}
}

// TestChangedConfigurationStillPlans changes one attribute, at the top and
// inside a list, next to a value the platform chose.
func TestChangedConfigurationStillPlans(t *testing.T) {
	f, pd := newFakeConsole(t)
	d := newDriver(t, pd, "hyperfluid_container_app")
	config := func(tag string, metricsPort int) tftypes.Value {
		return d.config(map[string]any{
			"env": f.harbor.String(), "slug": "orders-api", "image_repository": "nginx", "image_tag": tag,
			"ports": []any{
				map[string]any{"name": "http", "port": 8080, "protocol": "HTTP", "primary": true},
				map[string]any{"name": "metrics", "port": metricsPort, "protocol": "TCP"},
			},
		})
	}
	state := d.mustApply(tfState{value: value(d.typ, nil)}, config("1.27", 9090))
	off := false
	f.spec.VolumeBackupEnabled = &off
	state = d.refresh(state)
	for name, changed := range map[string]tftypes.Value{"image_tag": config("1.28", 9090), "ports": config("1.27", 9091)} {
		if p := d.plan(state, changed); p.err != nil || p.noop(state) {
			t.Errorf("%s: the change is not planned (err %v)", name, p.err)
		}
	}
}
