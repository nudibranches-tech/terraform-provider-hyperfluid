// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"testing"

	"github.com/nudibranches-tech/terraform-provider-hyperfluid/internal/console"
)

// An absent restriction is left alone, a lifted one is an explicit null, and
// the two cannot be asked for together.
func TestPatchSftpAccountBodyLiftsTheRestriction(t *testing.T) {
	bucket := "inbox"
	body := console.PatchSftpAccountRequest{Bucket: &bucket}

	raw, err := patchSftpAccountBody(body, PatchSftpAccountOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(raw); got != `{"bucket":"inbox"}` {
		t.Errorf("without the option: %s", got)
	}

	raw, err = patchSftpAccountBody(body, PatchSftpAccountOptions{LiftSourceRestriction: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(raw); got != `{"allowed_source_cidrs":null,"bucket":"inbox"}` {
		t.Errorf("lifting: %s", got)
	}

	body.AllowedSourceCidrs = &[]string{}
	raw, err = patchSftpAccountBody(body, PatchSftpAccountOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(raw); got != `{"allowed_source_cidrs":[],"bucket":"inbox"}` {
		t.Errorf("allowing no source: %s", got)
	}
	if _, err := patchSftpAccountBody(body, PatchSftpAccountOptions{LiftSourceRestriction: true}); err == nil {
		t.Error("a restriction both set and lifted was accepted")
	}
}
