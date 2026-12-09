output "family" {
  value = aws_ecs_task_definition.this.family
}

output "task_role_arn" {
  value = aws_iam_role.task.arn
}

output "task_role_name" {
  value = aws_iam_role.task.name
}

output "log_group_name" {
  value = aws_cloudwatch_log_group.this.name
}

output "service_name" {
  value = one(aws_ecs_service.this[*].name)
}

output "cpu_architecture" {
  value = one(aws_ecs_task_definition.this.runtime_platform).cpu_architecture
}

output "stop_timeout" {
  description = "Seconds between SIGTERM and SIGKILL, or null for ECS's default (30)."
  value       = var.stop_timeout
}

output "spot" {
  description = "Whether the service runs on Fargate Spot."
  value       = anytrue([for s in var.capacity_provider_strategy : s.capacity_provider == "FARGATE_SPOT"]) && var.create_service
}

output "scheduled" {
  description = "Whether the service runs only in working hours (var.schedule)."
  value       = length(aws_appautoscaling_scheduled_action.start) == 1
}

output "schedule" {
  description = "The working-hours actions: their cron expressions, time zone and task counts, or null."
  value = local.scheduled ? {
    timezone    = one(aws_appautoscaling_scheduled_action.start).timezone
    start       = one(aws_appautoscaling_scheduled_action.start).schedule
    stop        = one(aws_appautoscaling_scheduled_action.stop).schedule
    start_tasks = one(one(aws_appautoscaling_scheduled_action.start).scalable_target_action).max_capacity
    stop_tasks  = one(one(aws_appautoscaling_scheduled_action.stop).scalable_target_action).max_capacity
  } : null
}

output "containers" {
  description = "The container definitions, main container first, as registered in the first revision."
  value       = local.containers
}

output "desired_count" {
  value = var.desired_count
}
