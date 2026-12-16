# The map data loader (decision 0075, runbooks/geodata.md): `/geodata`
# from the API image, as writ_owner, which alone may change the reference
# tables. A one-off task a person runs with `aws ecs run-task`, giving
# the subcommand and its flags as the command; nothing schedules it. It
# reads each file from an https address, a source's own download or a
# presigned link to a converted file, so it needs no access to a bucket.
# A province's addresses are read into memory zipped, hence the memory.
# The deploy workflows register a new revision of it with every image,
# so the deploy role may pass its task role (local.task_role_arns).

module "geodata" {
  source = "../ecs-service"

  name               = local.workloads.geodata
  container_name     = "geodata"
  cluster_arn        = aws_ecs_cluster.this.arn
  image              = local.api_image
  entry_point        = ["/geodata"]
  execution_role_arn = aws_iam_role.execution["migrate"].arn
  log_retention_days = var.log_retention_days
  cpu_architecture   = var.cpu_architecture
  cpu                = 512
  memory             = 2048

  environment = {
    LOG_LEVEL = var.log_level
  }
  secrets = {
    DATABASE_URL = aws_secretsmanager_secret.db["owner-url"].arn
  }

  create_service = false
}
