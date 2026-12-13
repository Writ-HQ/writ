# syntax=docker/dockerfile:1

# Writ's Zitadel image (decision 0033): the official image, pinned by
# digest, plus the Amazon RDS certificate authorities, so that Zitadel can
# connect to its database with sslmode=verify-full as Writ's API does. The
# upstream image has no RDS authorities. Nothing else changes: Zitadel's
# code and configuration are untouched (AGPL-3.0, see the decision).
#
# Built by .github/workflows/zitadel.yml for linux/amd64 and linux/arm64
# with ZITADEL_IMAGE=ghcr.io/zitadel/zitadel@<digest from release.json>.
# No stage runs commands on the target platform, so no emulation is needed.

ARG ZITADEL_IMAGE

FROM --platform=$BUILDPLATFORM alpine:3.22 AS rds-ca
RUN wget -qO /global-bundle.pem https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem \
    && grep -q "BEGIN CERTIFICATE" /global-bundle.pem

FROM ${ZITADEL_IMAGE}
# No --chmod: it would give the new /etc/ssl/rds directory the same mode,
# and a directory without the execute bit cannot be entered, so Zitadel
# (not root) could not read the file. The defaults are 0755 and 0644.
COPY --from=rds-ca /global-bundle.pem /etc/ssl/rds/global-bundle.pem
