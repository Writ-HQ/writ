# Redis for rate limiting (decision 0021): ElastiCache for Valkey, which
# speaks the Redis protocol, in the private subnets. One node: the
# counters are worth nothing after a restart, and the API lets requests
# through while Redis is down. Encrypted at rest and in transit, and it
# requires a password, which is generated as an ephemeral value and
# written through write-only arguments, so it is in neither the plan nor
# the state file. The API gets the whole URL (REDIS_URL) as a secret.
#
# Off (redis_enabled = false) leaves rate limiting off, as without
# REDIS_URL. If the replication group is ever replaced, raise
# redis_credentials_version in the same apply, so that the secret is
# written again with the new endpoint and password.

locals {
  redis_on   = var.redis_enabled
  redis_port = 6379
}

ephemeral "random_password" "redis" {
  count = local.redis_on ? 1 : 0

  # ElastiCache allows 16 to 128 printable characters; letters and digits
  # need no escaping in a URL.
  length  = 64
  special = false
}

resource "aws_elasticache_subnet_group" "redis" {
  count = local.redis_on ? 1 : 0

  name       = "${local.name}-redis"
  subnet_ids = module.network.private_subnet_ids
}

resource "aws_security_group" "redis" {
  count = local.redis_on ? 1 : 0

  name        = "${local.name}-redis"
  description = "Redis for rate limiting, reachable only from the application tasks"
  vpc_id      = module.network.vpc_id

  tags = { Name = "${local.name}-redis" }
}

resource "aws_vpc_security_group_ingress_rule" "redis_from_tasks" {
  count = local.redis_on ? 1 : 0

  security_group_id            = aws_security_group.redis[0].id
  description                  = "Redis from the application tasks"
  referenced_security_group_id = aws_security_group.tasks.id
  ip_protocol                  = "tcp"
  from_port                    = local.redis_port
  to_port                      = local.redis_port
}

resource "aws_vpc_security_group_egress_rule" "tasks_redis" {
  count = local.redis_on ? 1 : 0

  security_group_id            = aws_security_group.tasks.id
  description                  = "Redis for rate limiting"
  referenced_security_group_id = aws_security_group.redis[0].id
  ip_protocol                  = "tcp"
  from_port                    = local.redis_port
  to_port                      = local.redis_port
}

resource "aws_elasticache_replication_group" "redis" {
  count = local.redis_on ? 1 : 0

  replication_group_id = "${local.name}-redis"
  description          = "Writ ${var.environment}: rate limiting"

  engine               = "valkey"
  engine_version       = var.redis_engine_version
  node_type            = var.redis_node_type
  num_cache_clusters   = 1
  port                 = local.redis_port
  parameter_group_name = "default.valkey${split(".", var.redis_engine_version)[0]}"

  subnet_group_name  = aws_elasticache_subnet_group.redis[0].name
  security_group_ids = [aws_security_group.redis[0].id]

  at_rest_encryption_enabled = true
  transit_encryption_enabled = true
  transit_encryption_mode    = "required"
  auth_token_wo              = ephemeral.random_password.redis[0].result
  auth_token_wo_version      = var.redis_credentials_version

  # Counters only: nothing to back up.
  snapshot_retention_limit   = 0
  automatic_failover_enabled = false
  apply_immediately          = true
}

resource "aws_secretsmanager_secret" "redis_url" {
  count = local.redis_on ? 1 : 0

  name                    = "${var.project}/${var.environment}/redis/url"
  recovery_window_in_days = 7
}

resource "aws_secretsmanager_secret_version" "redis_url" {
  count = local.redis_on ? 1 : 0

  secret_id = aws_secretsmanager_secret.redis_url[0].id
  # rediss: TLS, checked against the endpoint's name.
  secret_string_wo = format("rediss://:%s@%s:%d/0",
    ephemeral.random_password.redis[0].result,
    aws_elasticache_replication_group.redis[0].primary_endpoint_address,
    local.redis_port,
  )
  secret_string_wo_version = var.redis_credentials_version
}
