output "url" {
  value = local.api_url
}

output "public_api_url" {
  description = "Build the web app with NEXT_PUBLIC_API_URL set to this, so that its public pages can reach the API."
  value       = local.api_url
}

output "erasure_key_secret_name" {
  description = "Put ERASURE_KEY here before the first deploy (see the runbook)."
  value       = aws_secretsmanager_secret.erasure_key.name
}

output "alarms_topic_arn" {
  description = "Alarms go here. Each address in alarm_emails must confirm its subscription."
  value       = aws_sns_topic.alarms.arn
}

output "load_balancer_dns_name" {
  description = "Point the domain here (CNAME) when DNS is not in Route 53."
  value       = aws_lb.this.dns_name
}

output "certificate_validation_records" {
  description = "DNS records that prove ownership of the domain. Add them by hand when DNS is not in Route 53."
  value = [
    for o in aws_acm_certificate.this.domain_validation_options : {
      name  = o.resource_record_name
      type  = o.resource_record_type
      value = o.resource_record_value
    }
  ]
}

output "ecr_repository_urls" {
  value = { for k, r in aws_ecr_repository.this : k => r.repository_url }
}

output "github_deploy_role_arn" {
  description = "Set as the GitHub Actions variable AWS_DEPLOY_ROLE_ARN. Deploys also need DEPLOY_ENABLED set to true."
  value       = module.github_deploy.role_arn
}

output "cluster_name" {
  value = aws_ecs_cluster.this.name
}

output "log_groups" {
  value = merge(
    {
      api             = module.api.log_group_name
      migrate         = module.migrate.log_group_name
      purge           = module.purge.log_group_name
      bootstrap-roles = module.bootstrap_roles.log_group_name
    },
    { for m in module.web : "web" => m.log_group_name },
    { for m in module.worker : "worker" => m.log_group_name },
  )
}

output "database_address" {
  description = "Reachable only from inside the VPC."
  value       = module.database.address
}

output "bootstrap_roles_command" {
  description = "Creates the database roles. See the runbook before running it."
  value = join(" ", [
    "aws ecs run-task",
    "--region ${local.region}",
    "--cluster ${aws_ecs_cluster.this.name}",
    "--task-definition ${module.bootstrap_roles.family}",
    "--launch-type FARGATE",
    "--network-configuration 'awsvpcConfiguration={subnets=[${join(",", module.network.private_subnet_ids)}],securityGroups=[${aws_security_group.tasks.id}],assignPublicIp=DISABLED}'",
  ])
}

output "files_bucket" {
  description = "The private bucket of import and export files (decision 0032)."
  value       = aws_s3_bucket.files.bucket
}

output "alb_access_logs_bucket" {
  description = "The private bucket of the load balancer's access logs. They hold client IP addresses."
  value       = aws_s3_bucket.alb_logs.bucket
}

output "waf" {
  description = "The firewall's mode (block, count or off) and the log group of what it blocked or counted."
  value = {
    mode      = local.waf_on ? var.waf_mode : "off"
    log_group = one(aws_cloudwatch_log_group.waf[*].name)
  }
}

output "office_hours" {
  description = "When the environment runs (office_hours.tf): the schedules on the given time zone's clock, or null when it always runs."
  value = local.hours_on ? merge(local.hours, {
    timezone = var.office_hours.timezone
    database = module.database.identifier
    services = compact([module.api.service_name, one(module.web[*].service_name), one(module.worker[*].service_name)])
  }) : null
}

output "tasks" {
  description = "Each workload's CPU architecture, whether it runs on Fargate Spot, and its working-hours schedule (null when always on, or for one-off tasks)."
  value = {
    for k, m in merge(
      { api = module.api, migrate = module.migrate, purge = module.purge, bootstrap_roles = module.bootstrap_roles },
      { for w in module.web : "web" => w },
      { for w in module.worker : "worker" => w },
      ) : k => {
      cpu_architecture = m.cpu_architecture
      spot             = m.spot
      schedule         = m.schedule
    }
  }
}

output "nat" {
  description = "How the private subnets reach the internet: a NAT gateway or a NAT instance, and the public addresses the internet sees."
  value = {
    kind        = var.nat_instance ? "instance" : "gateway"
    instance_id = module.network.nat_instance_id
    public_ips  = module.network.nat_public_ips
  }
}
