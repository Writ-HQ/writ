# syntax=docker/dockerfile:1

# The web app as a Node server (Next.js standalone output), for AWS
# Fargate (decision 0081). Built for linux/amd64 or linux/arm64 (Graviton;
# staging runs on it). The build runs on the builder's own platform: the
# build tools (SWC, Tailwind, Lightning CSS) are native binaries for it,
# and the server's JavaScript is the same on every CPU. The one native
# library the server needs at run time, sharp (next/image), is fetched for
# the target CPU. The last stage only copies files, so no emulation is
# needed.
FROM --platform=$BUILDPLATFORM node:24-alpine AS build
ARG TARGETARCH
# Written into the build (NEXT_PUBLIC_* and next.config.ts's env):
# changing one takes a new image.
ARG NEXT_PUBLIC_API_URL=""
ARG NEXT_PUBLIC_SENTRY_DSN=""
ARG ABUSE_EMAIL=""
# The commit, for error reports' release (decision 0040).
ARG GIT_COMMIT=""
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1

COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund

COPY . .
RUN NEXT_OUTPUT=standalone SENTRY_RELEASE="$GIT_COMMIT" \
    NEXT_PUBLIC_API_URL="$NEXT_PUBLIC_API_URL" \
    NEXT_PUBLIC_SENTRY_DSN="$NEXT_PUBLIC_SENTRY_DSN" \
    ABUSE_EMAIL="$ABUSE_EMAIL" \
    npm run build

# sharp's prebuilt binary for the target CPU (npm says x64, Docker
# amd64) and Alpine's C library,
# beside the server, at the version Next.js was built with.
RUN --mount=type=cache,target=/root/.npm \
    case "$TARGETARCH" in amd64) cpu=x64 ;; *) cpu="$TARGETARCH" ;; esac \
    && cd .next/standalone \
    && npm install --no-save --no-audit --no-fund --no-package-lock \
       --os=linux --cpu="$cpu" --libc=musl \
       "sharp@$(node -p "require('/app/node_modules/sharp/package.json').version")"

# Node on Alpine, run as the unprivileged node user.
FROM node:24-alpine
WORKDIR /app
# KEEP_ALIVE_TIMEOUT (ms) must be longer than the load balancer's idle
# timeout of 60 seconds. Node's own 5 seconds can close a connection just
# as the load balancer uses it, which the visitor sees as a 502.
ENV NODE_ENV=production \
    NEXT_TELEMETRY_DISABLED=1 \
    PORT=3000 \
    HOSTNAME=0.0.0.0 \
    KEEP_ALIVE_TIMEOUT=75000
COPY --from=build --chown=node:node /app/.next/standalone ./
COPY --from=build --chown=node:node /app/.next/static ./.next/static
COPY --from=build --chown=node:node /app/public ./public
USER node
EXPOSE 3000
CMD ["node", "server.js"]
