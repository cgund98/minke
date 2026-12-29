# The image for agents that work on Minke itself, in containers: Minke's own, with what all
# Make targets need, and `scripts/app`. It holds no Docker, so the tests with Docker and VMs do
# not run in it. How to build it: compose.yml beside this.
#
# The base has Claude Code, git, curl, and Python.
FROM cgundlach13/minke-docker-agent:0.2.0

# After any change here, raise the image's tag in compose.yml and .minke/sandbox.toml.
# Downloads are for arm64. For another processor, their names and checksums change.

# As in backend/go.mod.
ARG GO_VERSION=1.26.10
ARG GO_SHA256=3f4227ce7b206a513e794f1393adb473a07b46e94d18bd15d1c684bbb7319797
# As in .github/workflows/ci.yml.
ARG GOLANGCI_LINT_VERSION=2.11.4
ARG GOLANGCI_LINT_SHA256=3bcfa2e6f3d32b2bf5cd75eaa876447507025e0303698633f722a05331988db4
ARG AIR_VERSION=1.68.0
ARG AIR_SHA256=e80e0b8ae990d9ecc99b257f5f1d114b69b7f0544e0e453ba077259f81a0aa70
ARG NODE_VERSION=24.24.0
ARG NODE_SHA256=1d72b6c0f94bed300f455af7a57c373b1b899cf6768c51176b336a200db5de31
# As in frontend/package.json.
ARG PNPM_VERSION=10.34.10
# Keep it equal to @playwright/test in frontend/pnpm-lock.yaml: each version of Playwright
# looks for its own build of WebKit.
ARG PLAYWRIGHT_VERSION=1.66.1
# CI takes the newest stable Rust.
ARG RUST_VERSION=1.101.0
ARG RUSTUP_VERSION=1.29.4
ARG RUSTUP_SHA256=62688ed6e38d7331725d3d7d6029811188350be85d74f07f6edf22929a8a9125
ARG UV_VERSION=0.14.0
ARG UV_SHA256=8c02faed8eca1fba99194a9ee56c4795ff78d894bb28559cc2898257d7a88fef
ARG FIZZBEE_VERSION=0.6.2
ARG FIZZBEE_SHA256=a8ade2483675625e19fe50b408e4000aa015c826ce7cff51c6c029aeae6bca03

# The store's path is set because pnpm otherwise makes one in the worktree, which is another
# file system than the home folder.
ENV PATH=/usr/local/go/bin:/usr/local/cargo/bin:$PATH \
    RUSTUP_HOME=/usr/local/rustup \
    PLAYWRIGHT_BROWSERS_PATH=/usr/local/share/playwright \
    npm_config_store_dir=/home/minke/.local/share/pnpm/store

# A C compiler for Rust and Go's race detector, the libraries that Tauri needs on Linux, ps
# for the scripts, and ssh-keygen for the tests of signed commits.
RUN set -eu; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        build-essential file gh jq openssh-client pkg-config procps xz-utils \
        libayatana-appindicator3-dev librsvg2-dev libssl-dev libwebkit2gtk-4.1-dev libxdo-dev; \
    rm -rf /var/lib/apt/lists/*

RUN set -eu; \
    test "$(dpkg --print-architecture)" = arm64; \
    cd /tmp; \
    fetch() { curl -fsSLo "$1" "$2"; echo "$3  $1" | sha256sum -c -; }; \
    fetch go.tar.gz "https://go.dev/dl/go${GO_VERSION}.linux-arm64.tar.gz" "${GO_SHA256}"; \
    tar -xzf go.tar.gz -C /usr/local --no-same-owner; \
    fetch lint.tar.gz "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/golangci-lint-${GOLANGCI_LINT_VERSION}-linux-arm64.tar.gz" "${GOLANGCI_LINT_SHA256}"; \
    tar -xzf lint.tar.gz -C /usr/local/bin --strip-components=1 --no-same-owner --wildcards '*/golangci-lint'; \
    fetch air.tar.gz "https://github.com/air-verse/air/releases/download/v${AIR_VERSION}/air_${AIR_VERSION}_linux_arm64.tar.gz" "${AIR_SHA256}"; \
    tar -xzf air.tar.gz -C /usr/local/bin --no-same-owner air; \
    fetch node.tar.xz "https://nodejs.org/dist/v${NODE_VERSION}/node-v${NODE_VERSION}-linux-arm64.tar.xz" "${NODE_SHA256}"; \
    tar -xJf node.tar.xz -C /usr/local --strip-components=1 --no-same-owner \
        --exclude='*/CHANGELOG.md' --exclude='*/LICENSE' --exclude='*/README.md'; \
    npm install --global "pnpm@${PNPM_VERSION}"; \
    fetch uv.tar.gz "https://github.com/astral-sh/uv/releases/download/${UV_VERSION}/uv-aarch64-unknown-linux-gnu.tar.gz" "${UV_SHA256}"; \
    tar -xzf uv.tar.gz -C /usr/local/bin --strip-components=1 --no-same-owner; \
    fetch rustup-init "https://static.rust-lang.org/rustup/archive/${RUSTUP_VERSION}/aarch64-unknown-linux-gnu/rustup-init" "${RUSTUP_SHA256}"; \
    chmod +x rustup-init; \
    CARGO_HOME=/usr/local/cargo ./rustup-init -y --no-modify-path --profile minimal \
        --default-toolchain "${RUST_VERSION}" --component rustfmt,clippy; \
    fetch fizzbee.tar.gz "https://github.com/fizzbee-io/fizzbee/releases/download/v${FIZZBEE_VERSION}/fizzbee-v${FIZZBEE_VERSION}-linux_arm.tar.gz" "${FIZZBEE_SHA256}"; \
    mkdir /opt/fizzbee; \
    tar -xzf fizzbee.tar.gz -C /opt/fizzbee --strip-components=1 --no-same-owner; \
    ln -s /opt/fizzbee/fizz /usr/local/bin/fizz; \
    rm -rf /tmp/* /root/.npm; \
    go version; \
    golangci-lint version; \
    air -v; \
    node --version; \
    pnpm --version; \
    uv --version; \
    cargo --version; \
    test -x /opt/fizzbee/fizzbee

# Everybody may write to the folder of browsers, so that an agent, which is not root, can
# install another one after an update of Playwright.
RUN set -eu; \
    npx --yes "playwright@${PLAYWRIGHT_VERSION}" install --with-deps webkit; \
    chmod -R a+rwX "${PLAYWRIGHT_BROWSERS_PATH}"; \
    rm -rf /var/lib/apt/lists/* /tmp/* /root/.npm

# As on a Mac, sh is bash. The end-to-end tests type into it, and Debian's own cannot edit a line.
RUN ln -sf bash /bin/sh

# Go cannot ask Git about a session's worktree here, and would refuse to build programs.
ENV GOFLAGS=-buildvcs=false

# No user and no entrypoint: Minke runs its containers as the person, with its own helper.
CMD ["bash"]
