# Own mailboxes (decision 0086): MAILBOX_SECRET_KEY seals the passwords
# of the mailboxes team members connect, for the API (which tests and
# saves them) and the worker (which sends invitations from them). Off
# unless own_mailboxes_enabled; without it, mailboxes cannot be connected
# and invitations go from Writ's address.
#
# Terraform creates only the empty secret; a person puts the value
# (openssl rand -base64 32) before the first deploy with
# own_mailboxes_enabled. A new value means everyone connects again.
#
# The tasks reach mail servers on 465 (TLS) and 587 (STARTTLS) through
# the NAT; the API and worker refuse any address that is not public.

locals {
  mailboxes_secrets = var.own_mailboxes_enabled ? { MAILBOX_SECRET_KEY = aws_secretsmanager_secret.mailbox_secret_key[0].arn } : {}
  mailbox_ports     = var.own_mailboxes_enabled ? { smtps = 465, submission = 587 } : {}
}

resource "aws_secretsmanager_secret" "mailbox_secret_key" {
  count = var.own_mailboxes_enabled ? 1 : 0

  name                    = "${var.project}/${var.environment}/app/mailbox-secret-key"
  description             = "MAILBOX_SECRET_KEY: 32 random bytes in base64 sealing own mailboxes' passwords (decision 0086). Set by a person."
  recovery_window_in_days = 30
}

resource "aws_vpc_security_group_egress_rule" "tasks_mail_submission" {
  for_each = local.mailbox_ports

  security_group_id = aws_security_group.tasks.id
  # EC2 refuses an apostrophe in a rule's description.
  description       = "Mail submission (${each.value}) to team members own mail servers, through the NAT"
  cidr_ipv4         = "0.0.0.0/0"
  ip_protocol       = "tcp"
  from_port         = each.value
  to_port           = each.value
}
