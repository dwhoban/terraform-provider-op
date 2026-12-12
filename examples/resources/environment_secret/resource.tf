resource "op_environment" "app" {
  name = "my-app-production"
}

# Value stored in Terraform state (marked sensitive).
resource "op_environment_secret" "log_level" {
  environment_id = op_environment.app.id
  name           = "LOG_LEVEL"
  value          = "info"
  concealed      = false
}

# Write-only value (Terraform 1.11+): never stored in state or plan.
# Bump value_wo_version to push a new value.
variable "database_url" {
  type      = string
  sensitive = true
  ephemeral = true
}

resource "op_environment_secret" "database_url" {
  environment_id   = op_environment.app.id
  name             = "DATABASE_URL"
  value_wo         = var.database_url
  value_wo_version = 1
}
