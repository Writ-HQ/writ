# Plans against a mocked AWS provider: no credentials, nothing created.
# Run with `terraform init -backend=false && terraform test`.

mock_provider "aws" {
  # The provider checks that policies are JSON even when mocked.
  mock_data "aws_iam_policy_document" {
    defaults = {
      json = "{\"Version\":\"2012-10-17\",\"Statement\":[]}"
    }
  }
  mock_data "aws_availability_zones" {
    defaults = {
      names = ["ca-central-1a", "ca-central-1b", "ca-central-1d"]
    }
  }
  mock_data "aws_caller_identity" {
    defaults = {
      account_id = "123456789012"
    }
  }
  mock_data "aws_region" {
    defaults = {
      region = "ca-central-1"
    }
  }
}

variables {
  name     = "writ-test"
  vpc_cidr = "10.20.0.0/16"
}

run "subnets" {
  command = plan

  assert {
    condition     = length(aws_subnet.public) == 2 && length(aws_subnet.private) == 2
    error_message = "Expected public and private subnets in two zones."
  }
  assert {
    condition     = alltrue([for s in concat(aws_subnet.public, aws_subnet.private) : s.map_public_ip_on_launch != true])
    error_message = "No subnet may assign public addresses automatically."
  }
  assert {
    condition     = length(setintersection(aws_subnet.public[*].cidr_block, aws_subnet.private[*].cidr_block)) == 0
    error_message = "Public and private subnet ranges must not overlap."
  }
  assert {
    condition     = length(aws_nat_gateway.this) == 1
    error_message = "One NAT gateway by default."
  }
  assert {
    condition     = length(aws_instance.nat) == 0 && length(aws_security_group.nat) == 0 && length(aws_eip.nat) == 1
    error_message = "No NAT instance by default: the managed gateway, with its one address."
  }
}

# Production: a NAT gateway in every zone, each zone routed to its own.
run "gateway_per_zone" {
  command = plan

  variables {
    single_nat_gateway = false
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 2 && length(aws_eip.nat) == 2 && length(aws_instance.nat) == 0
    error_message = "One NAT gateway and address per zone, and no NAT instance."
  }
}

# Staging: one fck-nat instance instead of the gateway.
run "nat_instance" {
  command = plan

  variables {
    nat_instance = true
  }

  override_data {
    target = data.aws_ami.fck_nat[0]
    values = {
      id = "ami-0123456789abcdef0"
    }
  }

  assert {
    condition     = length(aws_nat_gateway.this) == 0 && length(aws_instance.nat) == 1 && length(aws_eip.nat) == 1 && length(aws_eip_association.nat) == 1
    error_message = "With nat_instance, there is no NAT gateway: one instance with one Elastic IP."
  }
  assert {
    condition = (aws_instance.nat[0].instance_type == "t4g.nano" &&
      aws_instance.nat[0].source_dest_check == false &&
      aws_instance.nat[0].ami == "ami-0123456789abcdef0" &&
    aws_instance.nat[0].associate_public_ip_address == false)
    error_message = "A t4g.nano running the fck-nat image, forwarding traffic (source/destination check off)."
  }
  assert {
    condition     = toset(data.aws_ami.fck_nat[0].owners) == toset(["568608671756"]) && strcontains(jsonencode(data.aws_ami.fck_nat[0].filter), "fck-nat-al2023-hvm-1.4.0-*-arm64-ebs")
    error_message = "The image comes from fck-nat's account and is pinned to one release, arm64."
  }
  assert {
    condition     = aws_instance.nat[0].metadata_options[0].http_tokens == "required" && aws_instance.nat[0].root_block_device[0].encrypted == true
    error_message = "IMDSv2 only, and an encrypted disk."
  }
  assert {
    condition     = toset([for r in aws_vpc_security_group_ingress_rule.nat_from_private : r.cidr_ipv4]) == toset(aws_subnet.private[*].cidr_block)
    error_message = "Only the private subnets may send traffic to the NAT instance."
  }
  assert {
    condition     = alltrue([for r in aws_vpc_security_group_ingress_rule.nat_from_private : r.from_port == null && r.referenced_security_group_id == null]) && length(aws_vpc_security_group_ingress_rule.nat_from_private) == 2
    error_message = "No other ingress rule (no SSH): one rule per private subnet."
  }
  assert {
    condition     = alltrue([for r in aws_route.private_nat : r.nat_gateway_id == null])
    error_message = "The private subnets' default routes go to the instance, not a gateway."
  }
  assert {
    condition     = alltrue([for s in aws_subnet.private : s.map_public_ip_on_launch != true])
    error_message = "The tasks' subnets stay private."
  }
}

run "nat_instance_must_be_graviton" {
  command = plan

  variables {
    nat_instance      = true
    nat_instance_type = "t3.nano"
  }

  expect_failures = [var.nat_instance_type]
}
