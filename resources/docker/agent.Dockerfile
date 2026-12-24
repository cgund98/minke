# What a sandbox needs, a shell, git, and Claude Code, and what agents reach for in any
# project: curl and Python. Projects that need more start their own image from this one.
# How to build and push it: compose.yaml beside this.
FROM debian:trixie-slim

# From Anthropic's stable channel. After a change, raise the image's tag in compose.yaml.
ARG CLAUDE_VERSION=2.1.352

# The key that signs Claude Code's packages, 31DD DE24 DDFA B679 F42D 7BD2 BAA9 29FF 1A7E CACE.
ADD --chmod=644 --checksum=sha256:bd70a5e4a268002704024ceba7f8446024114e94f3f0bdd11c23a9e592be81c6 \
    https://downloads.claude.ai/keys/claude-code.asc /etc/apt/keyrings/claude-code.asc

RUN set -eu; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        ca-certificates curl git python3 python3-venv python-is-python3; \
    echo "deb [signed-by=/etc/apt/keyrings/claude-code.asc] https://downloads.claude.ai/claude-code/apt/stable stable main" \
        > /etc/apt/sources.list.d/claude-code.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends "claude-code=${CLAUDE_VERSION}-1"; \
    rm -rf /var/lib/apt/lists/*; \
    curl --version; \
    git --version; \
    python --version; \
    claude --version

# The image decides the version. Without a UTF-8 locale, some tools garble other characters.
ENV DISABLE_AUTOUPDATER=1 LANG=C.UTF-8

# No user and no entrypoint: Minke runs its containers as the person, with its own helper.
CMD ["bash"]
