output "vpc_id" {
  value = aws_vpc.this.id
}

output "public_subnet_ids" {
  value = aws_subnet.public[*].id
}

output "private_subnet_ids" {
  value = aws_subnet.private[*].id
}

output "nat_public_ips" {
  description = "Public addresses of the NAT gateways (or the NAT instance): what the internet sees when a task calls out."
  value       = aws_eip.nat[*].public_ip
}

output "nat_instance_id" {
  description = "The NAT instance, or null with NAT gateways."
  value       = one(aws_instance.nat[*].id)
}
