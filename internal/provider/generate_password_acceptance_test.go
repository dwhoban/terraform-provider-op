// Copyright (c) 2026 Dan Hoban
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

func TestAccCategoryItem_generatePassword(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	vaultID := testAccVaultID(t)
	resourceName := "op_item_login.test"
	config := func(username string) string {
		return fmt.Sprintf(`
resource "op_item_login" "test" {
  vault_id = %[1]q
  title    = "tf-acc generated password"
  username = %[2]q

  generate_password = {
    mode   = "random"
    length = 20
  }
}
`, vaultID, username)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("wendy"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("password"), knownvalue.Null()),
				},
			},
			{
				Config: config("wendy-updated"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("username"), knownvalue.StringExact("wendy-updated")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("password"), knownvalue.Null()),
				},
			},
		},
	})
}

func TestAccItem_generatePassword(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set")
	}
	vaultID := testAccVaultID(t)
	resourceName := "op_item.test"
	config := func(username string) string {
		return fmt.Sprintf(`
resource "op_item" "test" {
  vault_id = %[1]q
  title    = "tf-acc generated password item"
  category = "Login"

  fields = [
    { id = "username", title = "username", type = "Text", value = %[2]q },
    { id = "password", title = "password", type = "Concealed" },
  ]

  generate_password = {
    mode   = "random"
    length = 20
  }
}
`, vaultID, username)
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("wendy"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("fields").AtSliceIndex(1).AtMapKey("value"), knownvalue.Null()),
				},
			},
			{
				Config: config("wendy-updated"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("fields").AtSliceIndex(0).AtMapKey("value"), knownvalue.StringExact("wendy-updated")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("fields").AtSliceIndex(1).AtMapKey("value"), knownvalue.Null()),
				},
			},
		},
	})
}
