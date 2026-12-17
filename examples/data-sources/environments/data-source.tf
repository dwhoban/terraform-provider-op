data "op_environments" "all" {}

output "environment_names" {
  value = [for e in data.op_environments.all.environments : e.name]
}
