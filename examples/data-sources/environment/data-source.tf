data "op_environment" "app" {
  name = "my-app-production"
}

output "environment_id" {
  value = data.op_environment.app.id
}
