# syntax=docker/dockerfile:1
# The chatbot bundle and the Go binaries are architecture independent to build,
# so those stages run on the builder's own platform and Go cross-compiles for
# TARGETARCH. Only the final stage runs as the target (emulated for arm64 on an
# amd64 builder), which keeps multi-platform releases fast.
FROM --platform=$BUILDPLATFORM node:22-bookworm-slim AS chatbot
WORKDIR /src
COPY chatbot/package.json chatbot/package-lock.json chatbot/
RUN --mount=type=cache,target=/root/.npm npm --prefix chatbot ci --include=dev --no-audit --no-fund
COPY chatbot/ chatbot/
COPY web/app/ web/app/
RUN npm --prefix chatbot run build && test -f web/native-chat/index.html
FROM --platform=$BUILDPLATFORM golang:1.26.11-bookworm AS build
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
# Empty lets build-binaries.sh size parallelism from the builder's CPUs and memory.
ARG LOOPFORGE_BUILD_JOBS=
ENV LOOPFORGE_BUILD_JOBS=${LOOPFORGE_BUILD_JOBS}
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
# Ref updates must not invalidate the Go build cache.
COPY --exclude=.git . .
# Helpers do not embed the web UI, so they compile while the chatbot stage builds.
# The runner and gate binaries are built for every OS/arch regardless; GOOS and
# GOARCH pick the architecture of the binaries that run inside this image.
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build GOOS=${TARGETOS} GOARCH=${TARGETARCH} bash scripts/build-binaries.sh --helpers /out
COPY --from=chatbot /src/web/native-chat/ web/native-chat/
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build GOOS=${TARGETOS} GOARCH=${TARGETARCH} bash scripts/build-binaries.sh --platform /out
FROM node:22-bookworm
ARG CODEBUDDY_PACKAGE=@tencent-ai/codebuddy-code@2.167.0
RUN --mount=type=cache,target=/root/.npm apt-get update && apt-get install -y --no-install-recommends ca-certificates git openssh-client bash curl python3 ripgrep \
 && rm -rf /var/lib/apt/lists/* \
 && npm install -g @openai/codex@0.162.1 @deepseek-ai/dsh@0.2.2-rc.1 @wecom/cli@1.3.4 \
 && wecom-cli --version \
 && if [ -n "$CODEBUDDY_PACKAGE" ]; then npm install -g "$CODEBUDDY_PACKAGE"; fi
# OpenCode 2 is pinned, not tracked from a tag: its config document, subagent
# tool and npm package differ from OpenCode 1. The hash is the release tarball
# from the platform's own table (internal/runtime/cli_pinned.go).
ARG TARGETARCH
ARG OPENCODE_VERSION=2.4.3
ARG OPENCODE_SHA256_AMD64=e1fbde9c041bab547842149d09273f387aa4062fda51f9c16af7dc339abb01be
ARG OPENCODE_SHA256_ARM64=b6310e052c3403902f637f4a56890afe4e7d570fe131f153b198006d711741a3
RUN case "${TARGETARCH:-amd64}" in \
      amd64) arch=x64 sum="${OPENCODE_SHA256_AMD64}" ;; \
      arm64) arch=arm64 sum="${OPENCODE_SHA256_ARM64}" ;; \
      *) echo "unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && curl -fsSL -o /tmp/opencode.tgz "https://registry.npmjs.org/@opencode/cli-linux-${arch}/-/cli-linux-${arch}-${OPENCODE_VERSION}.tgz" \
 && echo "${sum}  /tmp/opencode.tgz" | sha256sum -c - \
 && tar -xzf /tmp/opencode.tgz -C /tmp package/bin/opencode \
 && install -m 0755 /tmp/package/bin/opencode /usr/local/bin/opencode \
 && rm -rf /tmp/package /tmp/opencode.tgz \
 && opencode --version
# OpenSpec is the sole specification source for preset delivery. Pin the
# standalone binary; the platform never downloads it at runtime.
ARG OPENSPEC_VERSION=2.2.0
ARG OPENSPEC_SHA256_AMD64=f91f0bc22ecd51279178bf91aaf6149ceba5b95dae9cc46f80f91fb14633e594
ARG OPENSPEC_SHA256_ARM64=a3d3f4398579358816a4e6e6306a4dac998f81fa5b3292edaa1a478d4acdd0d7
RUN case "${TARGETARCH:-amd64}" in \
      amd64) arch=x64 sum="${OPENSPEC_SHA256_AMD64}" ;; \
      arm64) arch=arm64 sum="${OPENSPEC_SHA256_ARM64}" ;; \
      *) echo "unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && curl -fsSL -o /tmp/openspec.tgz "https://github.com/Fission-AI/OpenSpec/releases/download/v${OPENSPEC_VERSION}/openspec-linux-${arch}.tar.gz" \
 && echo "${sum}  /tmp/openspec.tgz" | sha256sum -c - \
 && tar -xzf /tmp/openspec.tgz -C /tmp openspec \
 && install -m 0755 /tmp/openspec /usr/local/bin/openspec \
 && rm -f /tmp/openspec /tmp/openspec.tgz \
 && openspec --version
# A relocatable Python that sandboxes of images without python3 mount for the
# native CLI hooks (internal/runtime/toolchain.go). Its terminfo database has
# names differing only in case, which a case-insensitive data directory (macOS)
# cannot hold; the hooks never use curses.
ARG TARGETARCH
ARG PYTHON_STANDALONE=20261110/cpython-3.12.16+20261110
ARG PYTHON_STANDALONE_SHA256_AMD64=6a9e62dad033790aef722dbd370e0ce76ce17b73627ba3ae679f537049350b39
ARG PYTHON_STANDALONE_SHA256_ARM64=b6a41defec4975d94b4ff1950236e7383e5c02ba40ea48c9ec33c66087a35aab
RUN case "${TARGETARCH:-amd64}" in \
      amd64) arch=x86_64 sum="${PYTHON_STANDALONE_SHA256_AMD64}" ;; \
      arm64) arch=aarch64 sum="${PYTHON_STANDALONE_SHA256_ARM64}" ;; \
      *) echo "unsupported arch ${TARGETARCH}" >&2; exit 1 ;; \
    esac \
 && curl -fsSL -o /tmp/python.tar.gz "https://github.com/astral-sh/python-build-standalone/releases/download/${PYTHON_STANDALONE}-${arch}-unknown-linux-gnu-install_only_stripped.tar.gz" \
 && echo "${sum}  /tmp/python.tar.gz" | sha256sum -c - \
 && mkdir -p /app \
 && tar -xzf /tmp/python.tar.gz -C /app \
 && rm -f /tmp/python.tar.gz \
 && rm -rf /app/python/share/terminfo \
 && /app/python/bin/python3 -c 'import json,urllib.request,ctypes'
COPY --from=docker:27-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=docker:27-cli /usr/local/libexec/docker/cli-plugins/docker-buildx /usr/local/libexec/docker/cli-plugins/docker-buildx
WORKDIR /app
COPY --from=build /out/ /app/bin/
COPY deploy/presets/ /app/deploy/presets/
COPY LICENSE THIRD_PARTY_NOTICES.md /app/
COPY third_party/go/ /app/third_party/go/
ENV PATH="/app/bin:${PATH}"
# An explicit LOOPFORGE_COMMIT wins. Otherwise read HEAD from the build context
# so `docker build` stamps the same corner label as the release workflow.
ARG LOOPFORGE_COMMIT=
ARG LOOPFORGE_RELEASE_VERSION=
ENV LOOPFORGE_RELEASE_VERSION=${LOOPFORGE_RELEASE_VERSION}
RUN --mount=type=bind,source=.,target=/ctx,ro \
    sh /ctx/scripts/image-commit.sh /ctx /app/loopforge-commit
# The Compose upgrade checks the target image for support for migration 041.
LABEL io.loopforge.sandbox-catalog="inline"
EXPOSE 8080
ENTRYPOINT ["/app/bin/agentflow"]
