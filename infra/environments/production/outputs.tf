output "url" {
  value = module.production.url
}

output "load_balancer_dns_name" {
  value = module.production.load_balancer_dns_name
}

output "certificate_validation_records" {
  value = module.production.certificate_validation_records
}

output "ecr_repository_urls" {
  value = module.production.ecr_repository_urls
}

output "github_deploy_role_arn" {
  value = module.production.github_deploy_role_arn
}

output "log_groups" {
  value = module.production.log_groups
}

output "bootstrap_roles_command" {
  value = module.production.bootstrap_roles_command
}

output "public_api_url" {
  value = module.production.public_api_url
}

output "alarms_topic_arn" {
  value = module.production.alarms_topic_arn
}

output "erasure_key_secret_name" {
  value = module.production.erasure_key_secret_name
}

output "meta_secret_names" {
  value = module.production.meta_secret_names
}

output "mailbox_secret_key_secret_name" {
  value = module.production.mailbox_secret_key_secret_name
}

output "webhook_secret_key_secret_name" {
  value = module.production.webhook_secret_key_secret_name
}

output "map_tiles_bucket" {
  value = module.production.map_tiles_bucket
}

output "files_bucket" {
  value = module.production.files_bucket
}

output "alb_access_logs_bucket" {
  value = module.production.alb_access_logs_bucket
}

output "waf" {
  value = module.production.waf
}

output "office_hours" {
  value = module.production.office_hours
}

output "nat" {
  value = module.production.nat
}

output "tasks" {
  value = module.production.tasks
}

output "oidc_issuer" {
  value = module.production.oidc_issuer
}

output "zitadel" {
  value = module.production.zitadel
}

output "signin_secret_names" {
  value = module.production.signin_secret_names
}

output "error_report_key_secret_name" {
  value = module.production.error_report_key_secret_name
}

output "cost" {
  value = module.production.cost
}

output "web" {
  value = module.production.web
}
