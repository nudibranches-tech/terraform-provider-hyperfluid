// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// newFakeBuckets serves buckets named prefix + the requested name, and answers
// 404 to any other name.
func newFakeBuckets(t *testing.T, prefix string) (*fakeAPI, *tfDriver) {
	f, pd := newFakeAPI(t)
	names := map[string]bool{}
	f.on("POST", `/harbors/[^/]+/buckets`, func(_ string, raw []byte) (int, any) {
		name := prefix + decodeInto[hyperfluid.CreateHfBucketRequest](t, raw).Name
		names[name] = true
		return 201, hyperfluid.HfBucketView{Name: name, ZoneID: "default"}
	})
	f.on("GET", `/harbors/[^/]+/buckets/[^/]+`, func(path string, _ []byte) (int, any) {
		name := path[strings.LastIndex(path, "/")+1:]
		if !names[name] {
			return 404, map[string]string{"message": "not found"}
		}
		return 200, hyperfluid.HfBucketDetail{Name: name, ZoneID: "default", Ready: true}
	})
	f.on("DELETE", `/harbors/[^/]+/buckets/[^/]+`, func(path string, _ []byte) (int, any) {
		delete(names, path[strings.LastIndex(path, "/")+1:])
		return 204, nil
	})
	return f, newDriver(t, pd, "hyperfluid_bucket")
}

func stringAttr(t *testing.T, v tftypes.Value, name string) string {
	t.Helper()
	var attrs map[string]tftypes.Value
	var s string
	if err := v.As(&attrs); err != nil {
		t.Fatal(err)
	}
	if err := attrs[name].As(&s); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return s
}

// The names are those of a bucket "lake" on an external S3 zone and on the
// platform's own storage.
func TestBucketFullName(t *testing.T) {
	for _, prefix := range []string{"hf3f2b9c-acme-", ""} {
		t.Run("prefix "+prefix, func(t *testing.T) {
			f, d := newFakeBuckets(t, prefix)
			config := d.config(map[string]any{"env": f.env.String(), "name": "lake"})
			state := d.mustApply(tfState{value: value(d.typ, nil)}, config)
			full := prefix + "lake"
			if name, got := stringAttr(t, state.value, "name"), stringAttr(t, state.value, "full_name"); name != "lake" || got != full {
				t.Errorf("name %q, full_name %q, want lake and %s", name, got, full)
			}
			if id := stringAttr(t, state.value, "id"); id != f.env.String()+"/"+full {
				t.Errorf("id = %q", id)
			}

			imported, err := d.importState(f.env.String() + "/" + full)
			if err != nil {
				t.Fatalf("import: %v", err)
			}
			if got := stringAttr(t, d.refresh(imported).value, "full_name"); got != full {
				t.Errorf("imported full_name = %q", got)
			}

			if err := d.destroy(state); err != nil {
				t.Fatalf("destroy: %v", err)
			}
			if n := len(f.calls("DELETE", "/buckets/"+full)); n != 1 {
				t.Errorf("%d deletes of %s", n, full)
			}
		})
	}
}

// A state written before full_name existed names the bucket by its own name.
func TestBucketStateWithoutFullName(t *testing.T) {
	f, d := newFakeBuckets(t, "")
	config := d.config(map[string]any{"env": f.env.String(), "name": "lake"})
	state := d.mustApply(tfState{value: value(d.typ, nil)}, config)
	var attrs map[string]tftypes.Value
	if err := state.value.As(&attrs); err != nil {
		t.Fatal(err)
	}
	attrs["full_name"] = tftypes.NewValue(tftypes.String, nil)
	state = d.refresh(tfState{value: tftypes.NewValue(d.typ, attrs), private: state.private})
	if got := stringAttr(t, state.value, "full_name"); got != "lake" {
		t.Errorf("full_name = %q after a refresh", got)
	}
	if p := d.plan(state, config); p.err != nil || !p.noop(state) {
		t.Errorf("the refreshed state plans a change: %v %v", p.err, p.planned)
	}
}

// TestAccBucketResource exercises the full create → read → import → destroy
// lifecycle against a live cluster. Skipped unless HYPERFLUID_CREDENTIALS is set
// (see testAccPreCheck), so it is a no-op in CI without cluster access.
func TestAccBucketResource(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "hyperfluid_env" "default" {
  name = "default"
}

resource "hyperfluid_bucket" "test" {
  env = data.hyperfluid_env.default.id
  name   = "tf-acc-bucket"
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("hyperfluid_bucket.test", "name", "tf-acc-bucket"),
					resource.TestCheckResourceAttr("hyperfluid_bucket.test", "ready", "true"),
					// storage_zone_id is omitted → resolves to the primary zone.
					resource.TestCheckResourceAttr("hyperfluid_bucket.test", "storage_zone_id", "default"),
					resource.TestCheckResourceAttrSet("hyperfluid_bucket.test", "id"),
				),
			},
			{
				// Re-applying the same config (storage_zone_id omitted) must be a
				// no-op: the resolved "default" zone is held in state, so the bucket
				// is never planned for replacement. Guards against the Optional+Computed
				// plan-modifier ordering that would otherwise force perpetual recreate.
				Config: `
data "hyperfluid_env" "default" {
  name = "default"
}

resource "hyperfluid_bucket" "test" {
  env = data.hyperfluid_env.default.id
  name   = "tf-acc-bucket"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      "hyperfluid_bucket.test",
				ImportState:       true,
				ImportStateVerify: true,
				// An import only knows the full name.
				ImportStateVerifyIgnore: []string{"name"},
			},
		},
	})
}
