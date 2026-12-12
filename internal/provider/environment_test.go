// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
)

func TestParseEnvironmentSecretID(t *testing.T) {
	cases := []struct {
		id, env, name string
		wantErr       bool
	}{
		{id: "abc123/DATABASE_URL", env: "abc123", name: "DATABASE_URL"},
		{id: "abc123", wantErr: true},
		{id: "/NAME", wantErr: true},
		{id: "abc123/", wantErr: true},
		{id: "a/b/c", wantErr: true},
	}
	for _, tc := range cases {
		env, name, err := parseEnvironmentSecretID(tc.id)
		if tc.wantErr {
			if err == nil {
				t.Errorf("%q: expected error", tc.id)
			}
			continue
		}
		if err != nil || env != tc.env || name != tc.name {
			t.Errorf("%q: got (%q, %q, %v), want (%q, %q)", tc.id, env, name, err, tc.env, tc.name)
		}
	}
}

func TestIsEnvironmentNotFound(t *testing.T) {
	for msg, want := range map[string]bool{
		"environment couldn't be found": true,
		"invalid user input: encountered the following errors: no secret with the provided name was found in the Environment": true,
		"item not found":    true,
		"permission denied": false,
	} {
		if got := isEnvironmentNotFound(errors.New(msg)); got != want {
			t.Errorf("%q: got %v, want %v", msg, got, want)
		}
	}
	if isEnvironmentNotFound(nil) {
		t.Error("nil error reported as not found")
	}
}

func TestEnvironmentNamePatterns(t *testing.T) {
	for name, want := range map[string]bool{
		"prod": true, "my env": true, "": false, " prod": false, "prod ": false, "\tprod": false,
	} {
		if got := environmentNamePattern.MatchString(name); got != want {
			t.Errorf("environment name %q: got %v, want %v", name, got, want)
		}
	}
	for name, want := range map[string]bool{
		"DATABASE_URL": true, "_x": true, "a1": true, "1a": false, "A-B": false, "": false, "A B": false,
	} {
		if got := environmentSecretNamePattern.MatchString(name); got != want {
			t.Errorf("secret name %q: got %v, want %v", name, got, want)
		}
	}
}

func TestEnvironmentSecretEditInput(t *testing.T) {
	state := environmentSecretResourceModel{
		Name:           types.StringValue("A"),
		Value:          types.StringNull(),
		ValueWOVersion: types.Int64Value(1),
		Concealed:      types.BoolValue(true),
	}
	config := environmentSecretResourceModel{ValueWO: types.StringValue("wo-secret")}

	// Nothing changed: no fields sent, write-only value withheld.
	in := environmentSecretEditInput(state, state, config)
	if in.Name != nil || in.Value != nil || in.Concealed != nil {
		t.Fatalf("expected empty input, got %+v", in)
	}

	// Version bump sends the write-only value; rename and concealed flip are sent.
	plan := state
	plan.Name = types.StringValue("B")
	plan.ValueWOVersion = types.Int64Value(2)
	plan.Concealed = types.BoolValue(false)
	in = environmentSecretEditInput(plan, state, config)
	if in.Name == nil || *in.Name != "B" {
		t.Errorf("name: got %v", in.Name)
	}
	if in.Value == nil || *in.Value != "wo-secret" {
		t.Errorf("value: got %v", in.Value)
	}
	if in.Concealed == nil || *in.Concealed {
		t.Errorf("concealed: got %v", in.Concealed)
	}

	// A changed state-managed value is sent.
	state.Value = types.StringValue("old")
	plan = state
	plan.Value = types.StringValue("new")
	in = environmentSecretEditInput(plan, state, environmentSecretResourceModel{ValueWO: types.StringNull()})
	if in.Value == nil || *in.Value != "new" {
		t.Errorf("value: got %v", in.Value)
	}
}

// GetProviderSchema runs the framework's schema validation, which catches
// invalid combinations such as a Computed write-only attribute.
func TestProviderSchemaValid(t *testing.T) {
	server, err := providerserver.NewProtocol6WithError(New("test")())()
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Errorf("schema diagnostic: %s: %s", d.Summary, d.Detail)
		}
	}
	for _, name := range []string{"op_environment", "op_environment_secret"} {
		if _, ok := resp.ResourceSchemas[name]; !ok {
			t.Errorf("missing resource %s", name)
		}
	}
	for _, name := range []string{"op_environment", "op_environments", "op_environment_secrets", "op_environment_variables"} {
		if _, ok := resp.DataSourceSchemas[name]; !ok {
			t.Errorf("missing data source %s", name)
		}
	}
	if _, ok := resp.EphemeralResourceSchemas["op_environment_secret"]; !ok {
		t.Error("missing ephemeral resource op_environment_secret")
	}
}

func TestAccEnvironment_basicAndUpdate(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	resourceName := "op_environment.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentConfig(rName),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact(rName)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
			},
			{
				Config: testAccEnvironmentConfig(rName + "-renamed"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact(rName+"-renamed")),
				},
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"content_version", "updated_at"},
			},
		},
	})
}

func TestEnvironmentValidation(t *testing.T) {
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccEnvironmentConfig(" leading-space"),
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`whitespace`),
			},
			{
				Config: `
resource "op_environment_secret" "test" {
  environment_id = "x"
  name           = "1BAD"
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must match`),
			},
		},
	})
}

func TestAccEnvironmentSecret_basic(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	resourceName := "op_environment_secret.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentSecretConfig(rName, "API_KEY", "v1", true) + testAccEnvironmentSecretEphemeralConfig,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("value"), knownvalue.StringExact("v1")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("concealed"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("data.op_environment_secrets.test", tfjsonpath.New("secrets").AtSliceIndex(0).AtMapKey("value"), knownvalue.StringExact("v1")),
					statecheck.ExpectKnownValue("data.op_environment.test", tfjsonpath.New("name"), knownvalue.StringExact(rName)),
				},
			},
			{
				Config: testAccEnvironmentSecretConfig(rName, "API_TOKEN", "v2", false),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact("API_TOKEN")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("value"), knownvalue.StringExact("v2")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("concealed"), knownvalue.Bool(false)),
				},
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccEnvironmentSecret_writeOnly(t *testing.T) {
	rName := "tf-acc-" + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
	resourceName := "op_environment_secret.test"

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		Steps: []resource.TestStep{
			{
				Config: testAccEnvironmentSecretWOConfig(rName, "wo-1", 1),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("value"), knownvalue.Null()),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("value_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.op_environment_secrets.test", tfjsonpath.New("secrets").AtSliceIndex(0).AtMapKey("value"), knownvalue.StringExact("wo-1")),
				},
			},
			{
				Config: testAccEnvironmentSecretWOConfig(rName, "wo-2", 2),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("value"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.op_environment_secrets.test", tfjsonpath.New("secrets").AtSliceIndex(0).AtMapKey("value"), knownvalue.StringExact("wo-2")),
				},
			},
		},
	})
}

func testAccEnvironmentConfig(name string) string {
	return fmt.Sprintf(`
resource "op_environment" "test" {
  name = %[1]q
}
`, name)
}

func testAccEnvironmentSecretConfig(envName, secretName, value string, concealed bool) string {
	return fmt.Sprintf(`
resource "op_environment" "test" {
  name = %[1]q
}

resource "op_environment_secret" "test" {
  environment_id = op_environment.test.id
  name           = %[2]q
  value          = %[3]q
  concealed      = %[4]t
}

data "op_environment" "test" {
  id = op_environment.test.id
}

data "op_environment_secrets" "test" {
  environment = op_environment_secret.test.environment_id
}
`, envName, secretName, value, concealed)
}

// The ephemeral resource opens during plan, so it is only added while the
// secret's name is stable (a rename would look up the new name too early).
const testAccEnvironmentSecretEphemeralConfig = `
ephemeral "op_environment_secret" "test" {
  environment = op_environment_secret.test.environment_id
  name        = op_environment_secret.test.name
}
`

func testAccEnvironmentSecretWOConfig(envName, value string, version int) string {
	return fmt.Sprintf(`
resource "op_environment" "test" {
  name = %[1]q
}

resource "op_environment_secret" "test" {
  environment_id   = op_environment.test.id
  name             = "WO_SECRET"
  value_wo         = %[2]q
  value_wo_version = %[3]d
}

data "op_environment_secrets" "test" {
  environment = op_environment_secret.test.environment_id
  depends_on  = [op_environment_secret.test]
}
`, envName, value, version)
}
