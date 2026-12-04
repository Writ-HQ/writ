variable "name" {
  description = "Name prefix for every resource, for example writ-staging."
  type        = string
}

variable "vpc_cidr" {
  description = "IPv4 range of the VPC. Must not overlap another environment's if they are ever peered."
  type        = string
}

variable "az_count" {
  description = "Number of availability zones. The load balancer and RDS need at least two."
  type        = number
  default     = 2

  validation {
    condition     = var.az_count >= 2 && var.az_count <= 4
    error_message = "az_count must be between 2 and 4."
  }
}

variable "single_nat_gateway" {
  description = "Use one NAT gateway for all zones. Cheaper, but outbound traffic stops if its zone fails. Ignored with nat_instance."
  type        = bool
  default     = true
}

variable "nat_instance" {
  description = <<-EOT
    Route the private subnets through one small EC2 instance running
    fck-nat (nat_instance.tf) instead of managed NAT gateways. Far cheaper,
    but a single instance in one zone: outbound traffic stops while it is
    recovered or replaced. For staging; production keeps the gateways.
  EOT
  type        = bool
  default     = false
}

variable "nat_instance_type" {
  description = "Instance type of the NAT instance. Graviton (arm64) only: the fck-nat image is the arm64 one."
  type        = string
  default     = "t4g.nano"

  validation {
    condition     = can(regex("^[a-z]+[0-9]+g[a-z]*\\.", var.nat_instance_type))
    error_message = "nat_instance_type must be a Graviton (arm64) type, such as t4g.nano."
  }
}

variable "nat_instance_ami_version" {
  description = <<-EOT
    fck-nat release whose image the NAT instance runs. fck-nat re-publishes
    the latest release's image every six months with a new date in its
    name; the newest image of this release is used when the instance is
    created. Replacing the instance picks up a newer one (see
    docs/runbooks/staging.md).
  EOT
  type        = string
  default     = "1.4.0"

  validation {
    condition     = can(regex("^[0-9]+\\.[0-9]+\\.[0-9]+$", var.nat_instance_ami_version))
    error_message = "nat_instance_ami_version must be a release number such as 1.4.0."
  }
}
