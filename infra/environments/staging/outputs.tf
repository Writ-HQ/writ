output "url" {
  value = module.staging.url
}

output "load_balancer_dns_name" {
  value = module.staging.load_balancer_dns_name
}

output "certificate_validation_records" {
  value = module.staging.certificate_validation_records
}

output "ecr_repository_urls" {
  value = module.staging.ecr_repository_urls
}

output "github_deploy_role_arn" {
  value = module.staging.github_deploy_role_arn
}

output "log_groups" {
  value = module.staging.log_groups
}

output "bootstrap_roles_command" {
  value = module.staging.bootstrap_roles_command
}

output "public_api_url" {
  value = module.staging.public_api_url
}

output "alarms_topic_arn" {
  value = module.staging.alarms_topic_arn
}

output "erasure_key_secret_name" {
  value = module.staging.erasure_key_secret_name
}

output "meta_secret_names" {
  value = module.staging.meta_secret_names
}

output "mailbox_secret_key_secret_name" {
  value = module.staging.mailbox_secret_key_secret_name
}

output "webhook_secret_key_secret_name" {
  value = module.staging.webhook_secret_key_secret_name
}

output "map_tiles_bucket" {
  value = module.staging.map_tiles_bucket
}

output "files_bucket" {
  value = module.staging.files_bucket
}

output "alb_access_logs_bucket" {
  value = module.staging.alb_access_logs_bucket
}

output "waf" {
  value = module.staging.waf
}

output "office_hours" {
  value = module.staging.office_hours
}

output "nat" {
  value = module.staging.nat
}

output "tasks" {
  value = module.staging.tasks
}

output "oidc_issuer" {
  value = module.staging.oidc_issuer
}

output "zitadel" {
  value = module.staging.zitadel
}

output "signin_secret_names" {
  value = module.staging.signin_secret_names
}

output "error_report_key_secret_name" {
  value = module.staging.error_report_key_secret_name
}

output "cost" {
  value = module.staging.cost
}

output "web" {
  value = module.staging.web
}
