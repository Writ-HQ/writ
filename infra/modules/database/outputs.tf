output "address" {
  description = "Host name of the instance, resolvable only inside the VPC."
  value       = aws_db_instance.this.address
}

output "port" {
  value = aws_db_instance.this.port
}

output "db_name" {
  value = aws_db_instance.this.db_name
}

output "admin_username" {
  value = aws_db_instance.this.username
}

output "admin_secret_arn" {
  description = "Secrets Manager secret, managed by RDS, holding the admin password."
  value       = aws_db_instance.this.master_user_secret[0].secret_arn
}

output "security_group_id" {
  value = aws_security_group.this.id
}

output "arn" {
  value = aws_db_instance.this.arn
}

output "identifier" {
  description = "The instance identifier: the DBInstanceIdentifier dimension of its CloudWatch metrics."
  value       = aws_db_instance.this.identifier
}

output "backup_window" {
  value = aws_db_instance.this.backup_window
}

output "maintenance_window" {
  value = aws_db_instance.this.maintenance_window
}

output "instance_class" {
  value = aws_db_instance.this.instance_class
}

output "multi_az" {
  value = aws_db_instance.this.multi_az
}

output "backup_retention_days" {
  value = aws_db_instance.this.backup_retention_period
}

output "allowed_from" {
  description = "Labels of the security groups that may connect."
  value       = sort(keys(var.allowed_security_group_ids))
}
