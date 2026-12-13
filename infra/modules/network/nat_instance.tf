# A NAT instance instead of NAT gateways (var.nat_instance), for staging.
# It runs fck-nat (https://fck-nat.dev), an Amazon Linux 2023 image that
# forwards and masquerades traffic with no configuration, on a t4g.nano in
# the first public subnet, with its own Elastic IP. Every private subnet's
# default route points at its network interface; the tasks stay in the
# private subnets.
#
# - Only traffic from the private subnets may enter it. There is no SSH,
#   no key pair and no instance role.
# - EC2's simplified automatic recovery (on by default for t4g) moves it
#   to healthy hardware, with the same interface and address, if its host
#   fails. A failed zone stops outbound traffic until it is back.
# - The image is pinned to one fck-nat release (var.nat_instance_ami_version)
#   from fck-nat's publishing account. A newer image of that release does
#   not replace a running instance (ignore_changes below); replace it on
#   purpose, in working hours, as docs/runbooks/staging.md describes.

data "aws_ami" "fck_nat" {
  count = var.nat_instance ? 1 : 0

  most_recent = true
  # fck-nat's publishing account (https://fck-nat.dev/stable/deploying/).
  owners = ["568608671756"]

  filter {
    name   = "name"
    values = ["fck-nat-al2023-hvm-${var.nat_instance_ami_version}-*-arm64-ebs"]
  }

  filter {
    name   = "architecture"
    values = ["arm64"]
  }

  filter {
    name   = "root-device-type"
    values = ["ebs"]
  }
}

resource "aws_security_group" "nat" {
  count = var.nat_instance ? 1 : 0

  name        = "${var.name}-nat"
  description = "NAT instance: traffic from the private subnets only"
  vpc_id      = aws_vpc.this.id

  tags = { Name = "${var.name}-nat" }
}

# Whatever the private subnets send out. No other source: nothing on the
# internet, and nothing in the public subnets, can open a connection to it.
resource "aws_vpc_security_group_ingress_rule" "nat_from_private" {
  for_each = var.nat_instance ? { for i, s in aws_subnet.private : local.azs[i] => s.cidr_block } : {}

  security_group_id = aws_security_group.nat[0].id
  description       = "All traffic from the private subnet in ${each.key}"
  cidr_ipv4         = each.value
  ip_protocol       = "-1"
}

# Forwarded traffic leaves for wherever the tasks were sending it; the
# tasks' own security group already limits that to HTTPS.
resource "aws_vpc_security_group_egress_rule" "nat_out" {
  count = var.nat_instance ? 1 : 0

  security_group_id = aws_security_group.nat[0].id
  description       = "Forwarded traffic to the internet"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "-1"
}

resource "aws_instance" "nat" {
  count = var.nat_instance ? 1 : 0

  ami                    = data.aws_ami.fck_nat[0].id
  instance_type          = var.nat_instance_type
  subnet_id              = aws_subnet.public[0].id
  vpc_security_group_ids = [aws_security_group.nat[0].id]

  # It forwards packets that are neither from nor for itself.
  source_dest_check = false

  # The Elastic IP below is its public address.
  associate_public_ip_address = false

  metadata_options {
    http_endpoint = "enabled"
    http_tokens   = "required"
  }

  root_block_device {
    encrypted   = true
    volume_type = "gp3"
  }

  maintenance_options {
    auto_recovery = "default"
  }

  tags = { Name = "${var.name}-nat" }

  lifecycle {
    # A newer image of the pinned release must not replace the instance,
    # and cut outbound traffic, at an unrelated apply. Once the Elastic IP
    # is attached, AWS reports a public address, which would otherwise
    # replace the instance at every apply.
    ignore_changes = [ami, associate_public_ip_address]
  }

  depends_on = [aws_internet_gateway.this]
}

resource "aws_eip_association" "nat" {
  count = var.nat_instance ? 1 : 0

  allocation_id = aws_eip.nat[0].id
  instance_id   = aws_instance.nat[0].id
}
