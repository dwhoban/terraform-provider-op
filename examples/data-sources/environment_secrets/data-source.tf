data "op_environment_secrets" "app" {
  environment = "my-app-production"
}

output "secret_names" {
  value = [for s in data.op_environment_secrets.app.secrets : s.name]
}
