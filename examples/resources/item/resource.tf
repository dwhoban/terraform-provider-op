resource "op_item" "db" {
  vault_id = op_vault.infra.id
  title    = "Production database"
  category = "Login"
  tags     = ["terraform", "production"]

  fields = [
    { title = "username", type = "Text", value = "app" },
    { title = "password", type = "Concealed", value = var.db_password },
  ]

  delete_mode = "archive" # archive instead of permanent delete on destroy
}

resource "op_item" "generated_login" {
  vault_id = op_vault.infra.id
  title    = "Generated login"
  category = "Login"

  fields = [
    { id = "username", title = "username", type = "Text", value = "app" },
    { id = "password", title = "password", type = "Concealed" },
  ]

  generate_password = {
    mode   = "random"
    length = 32
  }
}
