// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestBuildSecretValueScmCredential(t *testing.T) {
	for name, tc := range map[string]struct {
		in   string
		want map[string]interface{}
	}{
		"token only": {
			`{"provider":"github","token":"ghp_x"}`,
			map[string]interface{}{"provider": "github", "token": "ghp_x"},
		},
		"every field": {
			`{"provider":"gitlab","username":"deploy","base_url":"https://gitlab.example.com","token":"glpat-x"}`,
			map[string]interface{}{"provider": "gitlab", "username": "deploy", "base_url": "https://gitlab.example.com", "token": "glpat-x"},
		},
		"blank optional fields are left out, a trailing slash is trimmed": {
			`{"provider":"forgejo","username":"  ","base_url":"https://forge.example.com/","token":"t"}`,
			map[string]interface{}{"provider": "forgejo", "base_url": "https://forge.example.com", "token": "t"},
		},
		"null optional fields": {
			`{"provider":"github","username":null,"base_url":null,"token":"t"}`,
			map[string]interface{}{"provider": "github", "token": "t"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := BuildSecretValue("scm_credential", tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var got map[string]interface{}
			if err := json.Unmarshal(raw, &got); err != nil {
				t.Fatal(err)
			}
			// The platform validates the bare credential, never an envelope.
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("value = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestBuildSecretValueScmCredentialRejects(t *testing.T) {
	const token = "ghp_super-secret-token"
	for name, in := range map[string]string{
		"not an object":        `"` + token + `"`,
		"not JSON":             token,
		"no provider":          `{"token":"` + token + `"}`,
		"unknown provider":     `{"provider":"bitbucket","token":"` + token + `"}`,
		"no token":             `{"provider":"github"}`,
		"blank token":          `{"provider":"github","token":"  "}`,
		"unknown key":          `{"provider":"github","token":"` + token + `","tokn":"x"}`,
		"a non-string field":   `{"provider":"github","token":"` + token + `","username":7}`,
		"a non-string token":   `{"provider":"github","token":["` + token + `"]}`,
		"a non-string baseurl": `{"provider":"github","token":"` + token + `","base_url":true}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := BuildSecretValue("scm_credential", in)
			if err == nil {
				t.Fatal("want an error")
			}
			if strings.Contains(err.Error(), token) {
				t.Errorf("the error quotes the token: %v", err)
			}
		})
	}
}

func TestBuildSecretValueUnknownType(t *testing.T) {
	if _, err := BuildSecretValue("oci_registry_config", "{}"); err == nil {
		t.Fatal("an unsupported type must be refused")
	}
}

// The wire shape is the stored shape: the platform writes `value` as given and
// serves it back as is, so a wrapper here would become the secret's content.
func TestBuildSecretValueSendsTheBareValue(t *testing.T) {
	for name, tc := range map[string]struct {
		secretType, in, wantJSON string
	}{
		"plaintext is a JSON string":                {"plaintext", "s3cr3t", `"s3cr3t"`},
		"plaintext that looks like JSON stays text": {"plaintext", `{"a":1}`, `"{\"a\":1}"`},
		"empty plaintext":                           {"plaintext", "", `""`},
		"json object":                               {"json", `{"feature_flags":{"beta":true}}`, `{"feature_flags":{"beta":true}}`},
		"json scalar":                               {"json", `42`, `42`},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := BuildSecretValue(tc.secretType, tc.in)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			wire, err := json.Marshal(map[string]interface{}{"value": got})
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			if want := `{"value":` + tc.wantJSON + `}`; string(wire) != want {
				t.Errorf("wire = %s, want %s", wire, want)
			}
		})
	}
}

func TestBuildSecretValueJSONRejectsInvalid(t *testing.T) {
	_, err := BuildSecretValue("json", "{not json")
	if err == nil {
		t.Fatal("expected an error for invalid JSON")
	}
}
