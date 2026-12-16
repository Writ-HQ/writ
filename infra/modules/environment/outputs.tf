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
    { for m in module.zitadel : "zitadel" => m.log_group_name },
    { for m in module.zitadel_setup : "zitadel-setup" => m.log_group_name },
    { for m in module.zitadel_init : "zitadel-init" => m.log_group_name },
    { for m in module.zitadel_bootstrap_db : "zitadel-bootstrap-db" => m.log_group_name },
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

output "map_tiles_bucket" {
  description = "Upload the basemap here as basemap.pmtiles (decision 0075); empty unless map_tiles_enabled."
  value       = var.map_tiles_enabled ? aws_s3_bucket.map_tiles[0].bucket : ""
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
    services = compact([module.api.service_name, one(module.web[*].service_name), one(module.worker[*].service_name), one(module.zitadel[*].service_name)])
    # The databases started and stopped.
    databases = concat([module.database.identifier], module.zitadel_database[*].identifier)
  }) : null
}

output "tasks" {
  description = "Each workload's CPU architecture, whether it runs on Fargate Spot, its working-hours schedule (null when always on, or for one-off tasks) and its task count."
  value = {
    for k, m in merge(
      { api = module.api, migrate = module.migrate, purge = module.purge, bootstrap_roles = module.bootstrap_roles },
      { for w in module.web : "web" => w },
      { for w in module.worker : "worker" => w },
      { for m in module.zitadel : "zitadel" => m },
      { for m in module.zitadel_setup : "zitadel_setup" => m },
      { for m in module.zitadel_init : "zitadel_init" => m },
      { for m in module.zitadel_bootstrap_db : "zitadel_bootstrap_db" => m },
      ) : k => {
      cpu_architecture = m.cpu_architecture
      spot             = m.spot
      schedule         = m.schedule
      desired_count    = m.desired_count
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

output "oidc_issuer" {
  description = "The issuer the API trusts: the environment's own Zitadel, or oidc_issuer. The web app's OIDC_ISSUER and the developers' devtoken use the same."
  value       = local.oidc_issuer
}

output "zitadel" {
  description = "The environment's Zitadel (decision 0033), or null: its address, what a person must put in place, and the one-off tasks to run, in order (docs/runbooks/zitadel.md)."
  value = local.zitadel_on ? {
    url     = local.zitadel_url
    host    = local.zitadel_host
    version = var.zitadel_version
    # Add these by hand when the host's zone is not in Route 53.
    certificate_validation_records = [
      for o in aws_acm_certificate.zitadel[0].domain_validation_options : {
        name  = o.resource_record_name
        type  = o.resource_record_type
        value = o.resource_record_value
      }
    ]
    dns_record_created = length(aws_route53_record.zitadel) == 1
    ecr_repository_urls = {
      for k, r in aws_ecr_repository.zitadel : k => r.repository_url
    }
    # Put exactly 32 characters here before the first setup, and keep a
    # copy offline. Never changed afterwards.
    masterkey_secret_name = aws_secretsmanager_secret.zitadel_masterkey[0].name
    # Read once, to sign in as zitadel-admin the first time.
    first_admin_password_secret_name = aws_secretsmanager_secret.zitadel["first-admin-password"].name
    login_client_pat_secret_name     = aws_secretsmanager_secret.zitadel["login-client-pat"].name
    database_address                 = module.zitadel_database[0].address
    database_identifier              = module.zitadel_database[0].identifier
    # Zitadel's SMTP settings, typed into its console with the SES SMTP
    # user's credentials (never stored by Terraform).
    smtp = {
      host      = "email-smtp.${local.region}.amazonaws.com:587"
      from      = local.zitadel_mail_from
      from_name = var.zitadel_mail_from_name
    }
    # In order: bootstrap_db and init once; then the upgrade workflow, which
    # builds the images, runs setup and starts the service.
    run_task_commands = {
      for k, m in {
        bootstrap_db = module.zitadel_bootstrap_db[0]
        init         = module.zitadel_init[0]
        setup        = module.zitadel_setup[0]
        } : k => join(" ", [
          "aws ecs run-task",
          "--region ${local.region}",
          "--cluster ${aws_ecs_cluster.this.name}",
          "--task-definition ${m.family}",
          "--launch-type FARGATE",
          "--network-configuration 'awsvpcConfiguration={subnets=[${join(",", module.network.private_subnet_ids)}],securityGroups=[${aws_security_group.zitadel_tasks[0].id}],assignPublicIp=DISABLED}'",
      ])
    }
  } : null
}

output "meta_secret_names" {
  description = "The Secrets Manager names a person fills when meta is set (docs/runbooks/pilot.md), by setting; empty when it is off."
  value = {
    META_APP_SECRET   = try(aws_secretsmanager_secret.meta["app-secret"].name, null)
    META_VERIFY_TOKEN = try(aws_secretsmanager_secret.meta["verify-token"].name, null)
    SOCIAL_TOKEN_KEY  = try(aws_secretsmanager_secret.meta["social-token-key"].name, null)
  }
}

output "mailbox_secret_key_secret_name" {
  description = "The Secrets Manager name of MAILBOX_SECRET_KEY when own_mailboxes_enabled, else null."
  value       = try(aws_secretsmanager_secret.mailbox_secret_key[0].name, null)
}

output "webhook_secret_key_secret_name" {
  description = "The Secrets Manager name of WEBHOOK_SECRET_KEY when webhooks_enabled, else null."
  value       = try(aws_secretsmanager_secret.webhook_secret_key[0].name, null)
}

output "signin_secret_names" {
  description = "The Secrets Manager names of the SIGNIN_* secrets when own_sign_in_enabled, else an empty map."
  value       = { for k, s in aws_secretsmanager_secret.signin : k => s.name }
}

output "error_report_key_secret_name" {
  description = "The Secrets Manager name of ERROR_REPORT_KEY when error_reports_enabled, else null."
  value       = try(aws_secretsmanager_secret.error_report_key[0].name, null)
}

output "cost" {
  description = "The switches that decide most of the bill: rate limiting's Redis, and the budget's alert thresholds in USD."
  value = {
    redis_enabled         = local.redis_on
    budget_thresholds_usd = var.budget_alert_thresholds_usd
  }
}

output "web" {
  description = "The web app (decision 0081): its address, and the secret a person fills with its cookie keys before the first deploy. Null while web is off."
  value = var.web_enabled ? {
    url                 = coalesce(var.web_url, local.api_url)
    own_host            = local.web_own_host
    session_secret_name = aws_secretsmanager_secret.session_secret[0].name
    redirect_hosts      = local.web_all_redirect_hosts
    # With web_dns_external: the records a person adds at the host's DNS
    # provider. The certificate's is known once Terraform has asked for it.
    dns = var.web_dns_external && local.web_own_host ? {
      traffic = { name = local.web_host, type = "CNAME", value = aws_lb.this.dns_name }
      certificate = [for o in aws_acm_certificate.web[local.web_host].domain_validation_options :
      { name = o.resource_record_name, type = o.resource_record_type, value = o.resource_record_value }]
    } : null
    # With web_redirect_hosts_external: the records a person adds in each
    # host's own zone. traffic is an alias (A) to the load balancer, as a
    # bare domain cannot be a CNAME.
    redirect_dns = { for h in(local.web_host != null ? var.web_redirect_hosts_external : []) : h => {
      traffic = { name = h, type = "A (alias)", value = aws_lb.this.dns_name, alias_zone_id = aws_lb.this.zone_id }
      certificate = [for o in aws_acm_certificate.web[h].domain_validation_options :
      { name = o.resource_record_name, type = o.resource_record_type, value = o.resource_record_value }]
    } }
  } : null
}
