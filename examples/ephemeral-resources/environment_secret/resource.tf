ephemeral "op_environment_secret" "db" {
  environment = "my-app-production"
  name        = "DATABASE_URL"
}

# Pass the value to a write-only argument of another resource, e.g.:
# resource "aws_db_instance" "main" {
#   password_wo         = ephemeral.op_environment_secret.db.value
#   password_wo_version = 1
# }
