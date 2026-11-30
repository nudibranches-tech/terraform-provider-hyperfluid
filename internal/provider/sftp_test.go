// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

const (
	keyAlice = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAliceAliceAliceAliceAliceAliceAliceAliceAlice"
	keyBob   = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIBobBobBobBobBobBobBobBobBobBobBobBobBobBob"
)

// fakeSftp serves one SFTP account, as the console stores it: a key keeps its
// type and body, its comment becomes the label when none is given, and source
// ranges are normalized.
type fakeSftp struct {
	*fakeAPI
	account console.SftpAccountView
	gone    bool
}

func newFakeSftp(t *testing.T) (*fakeSftp, *sftpAccountResource) {
	f, pd := newFakeAPI(t)
	fs := &fakeSftp{fakeAPI: f}
	store := func(in console.SftpKeyInput) console.SftpKeyView {
		fields := strings.Fields(in.PublicKey)
		k := console.SftpKeyView{
			Id: uuid.New(), KeyType: fields[0], PublicKey: fields[0] + " " + fields[1],
			Fingerprint: "SHA256:" + fields[1][len(fields[1])-8:], Label: in.Label, CreatedAt: time.Now(),
		}
		if k.Label == nil && len(fields) > 2 {
			k.Label = &fields[2]
		}
		return k
	}
	normalize := func(in *[]string) *[]string {
		if in == nil {
			return nil
		}
		out := []string{}
		for _, c := range *in {
			out = append(out, strings.Replace(c, "10.0.0.7/24", "10.0.0.0/24", 1))
		}
		return &out
	}
	f.on("POST", `/sftp-accounts`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[console.CreateSftpAccountRequest](t, raw)
		fs.account = console.SftpAccountView{
			Id: uuid.New(), HarborId: f.env, Login: req.Login, Bucket: req.Bucket, Access: req.Access,
			AllowedSourceCidrs: normalize(req.AllowedSourceCidrs), ServiceAccountId: uuid.New(),
			AuthorizedKeys: []console.SftpKeyView{}, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if req.Prefix != nil {
			fs.account.Prefix = *req.Prefix
		}
		for _, k := range req.AuthorizedKeys {
			fs.account.AuthorizedKeys = append(fs.account.AuthorizedKeys, store(k))
		}
		return 201, fs.account
	})
	f.on("POST", `/sftp-accounts/[^/]+/keys`, func(_ string, raw []byte) (int, any) {
		k := store(decodeInto[console.SftpKeyInput](t, raw))
		for _, have := range fs.account.AuthorizedKeys {
			if have.PublicKey == k.PublicKey {
				return 409, map[string]string{"message": "The key is already authorized on this account."}
			}
		}
		fs.account.AuthorizedKeys = append(fs.account.AuthorizedKeys, k)
		return 201, k
	})
	f.on("DELETE", `/sftp-accounts/[^/]+/keys/[^/]+`, func(p string, _ []byte) (int, any) {
		kept := []console.SftpKeyView{}
		for _, k := range fs.account.AuthorizedKeys {
			if !strings.HasSuffix(p, k.Id.String()) {
				kept = append(kept, k)
			}
		}
		fs.account.AuthorizedKeys = kept
		return 204, nil
	})
	f.on("GET", `/sftp-accounts/[^/]+`, func(string, []byte) (int, any) {
		if fs.gone {
			return 404, map[string]string{"message": "not found"}
		}
		return 200, fs.account
	})
	f.on("PATCH", `/sftp-accounts/[^/]+`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[console.PatchSftpAccountRequest](t, raw)
		if req.Bucket != nil {
			fs.account.Bucket = *req.Bucket
		}
		if req.Prefix != nil {
			fs.account.Prefix = *req.Prefix
		}
		if req.Access != nil {
			fs.account.Access = *req.Access
		}
		if strings.Contains(string(raw), `"allowed_source_cidrs":null`) {
			fs.account.AllowedSourceCidrs = nil
		} else if req.AllowedSourceCidrs != nil {
			fs.account.AllowedSourceCidrs = normalize(req.AllowedSourceCidrs)
		}
		return 200, fs.account
	})
	f.on("DELETE", `/sftp-accounts/[^/]+`, func(string, []byte) (int, any) {
		fs.gone = true
		return 204, nil
	})
	return fs, &sftpAccountResource{p: pd}
}

func sftpKey(publicKey, label string) attr.Value {
	l := types.StringNull()
	if label != "" {
		l = types.StringValue(label)
	}
	return types.ObjectValueMust(sftpKeyType.AttrTypes, map[string]attr.Value{"public_key": types.StringValue(publicKey), "label": l})
}

func sftpKeys(keys ...attr.Value) types.Set {
	return types.SetValueMust(sftpKeyType, keys)
}

func cidrSet(cidrs ...string) types.Set {
	values := make([]attr.Value, 0, len(cidrs))
	for _, c := range cidrs {
		values = append(values, types.StringValue(c))
	}
	return types.SetValueMust(types.StringType, values)
}

func sftpAccountPlan(f *fakeAPI) sftpAccountModel {
	return sftpAccountModel{
		ID: types.StringUnknown(), Env: types.StringValue(f.env.String()), Login: types.StringValue("partner"),
		Bucket: types.StringValue("inbox"), Prefix: types.StringValue(""), Access: types.StringValue("upload_only"),
		AllowedSourceCidrs: types.SetNull(types.StringType),
		AuthorizedKeys:     sftpKeys(sftpKey(keyAlice+" alice@laptop", "")),
		ServiceAccountID:   types.StringUnknown(), SourceRestrictionUnenforceable: types.BoolUnknown(),
	}
}

// The key keeps the text and the unset label of the configuration, although the
// platform stores it without its comment and labels it with it; an absent
// restriction is not sent.
func TestSftpAccountCreate(t *testing.T) {
	f, r := newFakeSftp(t)
	l := newLifecycle[sftpAccountModel](t, r)
	plan := sftpAccountPlan(f.fakeAPI)
	got, d := l.create(plan)
	mustSucceed(t, d)

	body := f.calls("POST", `/sftp-accounts`)[0].body
	if _, ok := body["allowed_source_cidrs"]; ok {
		t.Errorf("create body restricts the sources, which the config does not: %v", body)
	}
	if body["login"] != "partner" || body["bucket"] != "inbox" || body["access"] != "upload_only" {
		t.Errorf("create body = %v", body)
	}
	if !got.AuthorizedKeys.Equal(plan.AuthorizedKeys) || !got.AllowedSourceCidrs.IsNull() || got.ServiceAccountID.IsNull() {
		t.Errorf("state = %+v", got)
	}
	read, _, d := l.read(got)
	mustSucceed(t, d)
	if !read.AuthorizedKeys.Equal(plan.AuthorizedKeys) {
		t.Errorf("a refresh rewrites the keys: %v", read.AuthorizedKeys)
	}
}

// An empty set allows no source and is sent as `[]`; ranges the platform
// normalizes keep the configured spelling.
func TestSftpAccountSourceRanges(t *testing.T) {
	f, r := newFakeSftp(t)
	l := newLifecycle[sftpAccountModel](t, r)
	plan := sftpAccountPlan(f.fakeAPI)
	plan.AllowedSourceCidrs = cidrSet()
	created, d := l.create(plan)
	mustSucceed(t, d)
	if list, ok := f.calls("POST", `/sftp-accounts`)[0].body["allowed_source_cidrs"].([]any); !ok || len(list) != 0 {
		t.Errorf("create body = %v, want an empty list", f.calls("POST", `/sftp-accounts`)[0].body)
	}
	if created.AllowedSourceCidrs.IsNull() || len(created.AllowedSourceCidrs.Elements()) != 0 {
		t.Errorf("allowed_source_cidrs = %v, want an empty set", created.AllowedSourceCidrs)
	}

	next := created
	next.AllowedSourceCidrs = cidrSet("10.0.0.7/24", "192.0.2.1/32")
	restricted, d := l.update(next, created)
	mustSucceed(t, d)
	if !restricted.AllowedSourceCidrs.Equal(next.AllowedSourceCidrs) {
		t.Errorf("allowed_source_cidrs = %v, want the configured spelling", restricted.AllowedSourceCidrs)
	}

	// Removing the attribute lifts the restriction with an explicit null.
	next = restricted
	next.AllowedSourceCidrs = types.SetNull(types.StringType)
	lifted, d := l.update(next, restricted)
	mustSucceed(t, d)
	patches := f.calls("PATCH", `/sftp-accounts/[^/]+`)
	if v, ok := patches[len(patches)-1].body["allowed_source_cidrs"]; !ok || v != nil {
		t.Errorf("PATCH body = %v, want an explicit null", patches[len(patches)-1].body)
	}
	if !lifted.AllowedSourceCidrs.IsNull() {
		t.Errorf("allowed_source_cidrs = %v, want null", lifted.AllowedSourceCidrs)
	}
}

// The declared set is reconciled: a new key is added before the removed one is
// revoked, a relabelled key is revoked and added again, and nothing else is
// patched.
func TestSftpAccountReconcilesKeys(t *testing.T) {
	f, r := newFakeSftp(t)
	l := newLifecycle[sftpAccountModel](t, r)
	created, d := l.create(sftpAccountPlan(f.fakeAPI))
	mustSucceed(t, d)

	next := created
	next.AuthorizedKeys = sftpKeys(sftpKey(keyBob, "bob"))
	swapped, d := l.update(next, created)
	mustSucceed(t, d)
	if len(f.calls("PATCH", `/sftp-accounts/[^/]+`)) != 0 {
		t.Error("a key change patched the account")
	}
	var order []string
	for _, c := range f.requests {
		if strings.Contains(c.path, "/keys") {
			order = append(order, c.method)
		}
	}
	if strings.Join(order, ",") != "POST,DELETE" {
		t.Errorf("key calls = %v, want the new key added before the old one is revoked", order)
	}
	if len(f.account.AuthorizedKeys) != 1 || f.account.AuthorizedKeys[0].PublicKey != keyBob || !swapped.AuthorizedKeys.Equal(next.AuthorizedKeys) {
		t.Errorf("keys = %+v / %v", f.account.AuthorizedKeys, swapped.AuthorizedKeys)
	}

	next = swapped
	next.AuthorizedKeys = sftpKeys(sftpKey(keyBob, "bob (new laptop)"))
	relabelled, d := l.update(next, swapped)
	mustSucceed(t, d)
	if len(f.account.AuthorizedKeys) != 1 || *f.account.AuthorizedKeys[0].Label != "bob (new laptop)" ||
		!relabelled.AuthorizedKeys.Equal(next.AuthorizedKeys) {
		t.Errorf("keys = %+v / %v", f.account.AuthorizedKeys, relabelled.AuthorizedKeys)
	}
}

func TestSftpAccountUpdateImportAndDelete(t *testing.T) {
	f, r := newFakeSftp(t)
	l := newLifecycle[sftpAccountModel](t, r)
	created, d := l.create(sftpAccountPlan(f.fakeAPI))
	mustSucceed(t, d)

	next := created
	next.Access = types.StringValue("read_write")
	next.Prefix = types.StringValue("incoming/")
	updated, d := l.update(next, created)
	mustSucceed(t, d)
	body := f.calls("PATCH", `/sftp-accounts/[^/]+`)[0].body
	if body["access"] != "read_write" || body["prefix"] != "incoming/" || len(body) != 2 {
		t.Errorf("PATCH body = %v, want only what changed", body)
	}
	if updated.Access.ValueString() != "read_write" || updated.Prefix.ValueString() != "incoming/" {
		t.Errorf("updated = %+v", updated)
	}

	// An import reads the key as the platform stores it, labelled by its comment.
	imported, d := l.importAndRead(f.env.String() + "/" + created.ID.ValueString())
	mustSucceed(t, d)
	if !imported.AuthorizedKeys.Equal(sftpKeys(sftpKey(keyAlice, "alice@laptop"))) || imported.Login.ValueString() != "partner" {
		t.Errorf("imported = %+v", imported)
	}
	_, d = l.importAndRead(created.ID.ValueString())
	mustFail(t, d, "<environment id>/<account id>")

	mustSucceed(t, l.destroy(updated))
	_, removed, d := l.read(updated)
	mustSucceed(t, d)
	if !removed {
		t.Error("a deleted account stays in state")
	}
}

func TestSftpAccountFeatureDisabled(t *testing.T) {
	f, pd := newFakeAPI(t)
	f.on("POST", `/sftp-accounts`, func(string, []byte) (int, any) {
		return 403, map[string]string{"message": "Your organization does not have access to the SFTP feature"}
	})
	_, d := newLifecycle[sftpAccountModel](t, &sftpAccountResource{p: pd}).create(sftpAccountPlan(f))
	mustFail(t, d, "sftp_enabled")
}

func TestSameSourceRanges(t *testing.T) {
	for _, c := range []struct {
		a, b []string
		want bool
	}{
		{[]string{"10.0.0.7/24"}, []string{"10.0.0.0/24"}, true},
		{[]string{"192.0.2.1", "10.0.0.0/8", "10.0.0.0/8"}, []string{"10.0.0.0/8", "192.0.2.1/32"}, true},
		{[]string{"10.0.0.0/8"}, []string{"10.0.0.0/16"}, false},
		{[]string{"10.0.0.0/8"}, []string{}, false},
		{[]string{"not a range"}, []string{"not a range"}, false},
	} {
		if got := sameSourceRanges(c.a, c.b); got != c.want {
			t.Errorf("sameSourceRanges(%v, %v) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// fakeSftpSettings serves the organization's settings over two zones. The
// primary's front is published publishAfter reads after the exposure is set.
type fakeSftpSettings struct {
	*fakeAPI
	exposure     console.SftpExposure
	second       *console.SftpExposure // the other zone's, when it differs
	reads        int
	publishAfter int
}

func newFakeSftpSettings(t *testing.T) (*fakeSftpSettings, *sftpSettingsResource) {
	f, pd := newFakeAPI(t)
	fs := &fakeSftpSettings{fakeAPI: f, exposure: console.SftpExposureNone, publishAfter: 1}
	view := func() console.SftpSettingsView {
		exposure, other := fs.exposure, fs.exposure
		if fs.second != nil {
			other = *fs.second
		}
		internal, mode := "s0-sftp.org.svc:2222", console.SftpClientAddressProxyProtocol
		primary := console.SftpZoneView{
			ZoneId: "default", Enabled: true, Exposure: &exposure, InternalEndpoint: &internal,
			HostKeyFingerprints: []string{"SHA256:hostkey"}, Conditions: []console.SftpConditionView{},
			ClientAddress: &mode, SourceRestrictionsEnforceable: true,
		}
		if exposure == console.SftpExposureTcpRoute && fs.reads >= fs.publishAfter {
			endpoint, port := "sftp://sftp.example.test:30022", int32(30022)
			primary.Endpoint, primary.PublicPort = &endpoint, &port
		}
		archive := console.SftpZoneView{
			ZoneId: "archive", Enabled: false, Exposure: &other,
			HostKeyFingerprints: []string{}, Conditions: []console.SftpConditionView{},
		}
		return console.SftpSettingsView{Zones: []console.SftpZoneView{primary, archive}}
	}
	f.on("GET", `/storage/sftp`, func(string, []byte) (int, any) {
		fs.reads++
		return 200, view()
	})
	f.on("PATCH", `/storage/sftp`, func(_ string, raw []byte) (int, any) {
		fs.exposure, fs.second, fs.reads = decodeInto[console.PatchSftpSettingsRequest](t, raw).Exposure, nil, 0
		return 200, view()
	})
	return fs, &sftpSettingsResource{p: pd, interval: time.Millisecond, timeout: 50 * time.Millisecond}
}

func sftpSettingsPlan(exposure string) sftpSettingsModel {
	return sftpSettingsModel{ID: types.StringUnknown(), Exposure: types.StringValue(exposure), Zones: types.ListUnknown(sftpZoneType)}
}

func sftpZones(t *testing.T, m sftpSettingsModel) []sftpZoneModel {
	t.Helper()
	var zones []sftpZoneModel
	mustSucceed(t, m.Zones.ElementsAs(t.Context(), &zones, false))
	return zones
}

// Exposing waits for the enabled zone's public endpoint; a zone without SFTP is
// not waited for. Destroying sets the exposure back to none.
func TestSftpSettingsExposeAndDestroy(t *testing.T) {
	f, r := newFakeSftpSettings(t)
	f.publishAfter = 3
	l := newLifecycle[sftpSettingsModel](t, r)
	created, d := l.create(sftpSettingsPlan("tcp_route"))
	mustSucceed(t, d)
	if len(d) != 0 {
		t.Errorf("diagnostics = %v, want none", d)
	}
	zones := sftpZones(t, created)
	if created.ID.ValueString() != f.org.String() || created.Exposure.ValueString() != "tcp_route" || len(zones) != 2 ||
		zones[0].Endpoint.ValueString() != "sftp://sftp.example.test:30022" || zones[0].PublicPort.ValueInt64() != 30022 ||
		!zones[0].SourceRestrictionsEnforceable.ValueBool() || zones[0].ClientAddress.ValueString() != "proxy_protocol" ||
		!zones[1].Endpoint.IsNull() || zones[1].Enabled.ValueBool() {
		t.Errorf("created = %+v / %+v", created, zones)
	}

	mustSucceed(t, l.destroy(created))
	patches := f.calls("PATCH", `/storage/sftp`)
	if patches[len(patches)-1].body["exposure"] != "none" {
		t.Errorf("destroy sent %v, want the exposure reset", patches[len(patches)-1].body)
	}
}

// A front that is not published in time is a warning: the setting is saved.
func TestSftpSettingsUnpublishedFrontIsAWarning(t *testing.T) {
	f, r := newFakeSftpSettings(t)
	f.publishAfter = 1 << 30
	got, d := newLifecycle[sftpSettingsModel](t, r).create(sftpSettingsPlan("tcp_route"))
	mustSucceed(t, d)
	if d.WarningsCount() != 1 || got.Exposure.ValueString() != "tcp_route" || !sftpZones(t, got)[0].Endpoint.IsNull() {
		t.Errorf("warnings = %v, state = %+v", d.Warnings(), got)
	}
}

// A zone that disagrees with the saved setting shows as drift, so the next
// apply writes the setting to every zone again.
func TestSftpSettingsZoneDrift(t *testing.T) {
	f, r := newFakeSftpSettings(t)
	l := newLifecycle[sftpSettingsModel](t, r)
	created, d := l.create(sftpSettingsPlan("none"))
	mustSucceed(t, d)
	if len(f.calls("GET", `/storage/sftp`)) != 0 {
		t.Error("an unexposed front was waited for")
	}
	same, _, d := l.read(created)
	mustSucceed(t, d)
	if same.Exposure.ValueString() != "none" {
		t.Errorf("exposure = %v", same.Exposure)
	}

	exposed := console.SftpExposureTcpRoute
	f.second = &exposed
	drifted, _, d := l.read(created)
	mustSucceed(t, d)
	if drifted.Exposure.ValueString() != "tcp_route" {
		t.Errorf("exposure = %v, want the differing zone's", drifted.Exposure)
	}

	imported, d := l.importAndRead("anything")
	mustSucceed(t, d)
	if imported.ID.ValueString() != f.org.String() {
		t.Errorf("imported id = %v", imported.ID)
	}
}

func TestSftpSettingsAndImageSignaturesDataSources(t *testing.T) {
	f, r := newFakeSftpSettings(t)
	f.exposure = console.SftpExposureTcpRoute
	got, d := readDataSource(t, &sftpSettingsDataSource{p: r.p}, sftpSettingsModel{Zones: types.ListNull(sftpZoneType)})
	mustSucceed(t, d)
	zones := sftpZones(t, got)
	if got.Exposure.ValueString() != "tcp_route" || len(zones) != 2 || zones[0].Endpoint.IsNull() ||
		zones[0].InternalEndpoint.ValueString() != "s0-sftp.org.svc:2222" {
		t.Errorf("data source = %+v / %+v", got, zones)
	}

	signed, unsigned := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	f.on("POST", `/image-trust/digests`, func(_ string, raw []byte) (int, any) {
		req := decodeInto[console.DigestSignaturesRequest](t, raw)
		out := console.DigestSignaturesResponse{}
		for _, digest := range req.Digests {
			s := console.DigestSignature{Digest: digest, Signers: []string{}}
			if digest == signed {
				s.Signed, s.Signers = true, []string{"release@example.test"}
			}
			out.Signatures = append([]console.DigestSignature{s}, out.Signatures...)
		}
		return 200, out
	})
	sigs, d := readDataSource(t, &imageSignaturesDataSource{p: r.p}, imageSignaturesModel{
		Digests:    types.SetValueMust(types.StringType, []attr.Value{types.StringValue(unsigned), types.StringValue(signed)}),
		Signatures: types.ListNull(imageSignatureType),
	})
	mustSucceed(t, d)
	var list []imageSignatureModel
	mustSucceed(t, sigs.Signatures.ElementsAs(t.Context(), &list, false))
	if len(list) != 2 || list[0].Digest.ValueString() != signed || !list[0].Signed.ValueBool() ||
		list[1].Signed.ValueBool() || len(list[0].Signers.Elements()) != 1 {
		t.Errorf("signatures = %+v", list)
	}
}
