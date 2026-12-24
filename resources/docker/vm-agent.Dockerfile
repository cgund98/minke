# The image for agents in VMs: the one for containers, with a Docker of the agent's own, which
# nobody could use in a container. Projects that need more start their own image from this
# one. How to build and push it: compose.yaml beside this.
FROM cgundlach13/minke-docker-agent:0.2.0

# The key that signs Docker's packages, 9DC8 5822 9FC7 DD38 854A E2D8 8D81 803C 0EBF CD88.
ADD --chmod=644 --checksum=sha256:1500c1f56fa9e26b9b8f42452a553675796ade0807cdce11975eb98170b3a570 \
    https://download.docker.com/linux/debian/gpg /etc/apt/keyrings/docker.asc

RUN set -eu; \
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/debian trixie stable" \
        > /etc/apt/sources.list.d/docker.list; \
    apt-get update; \
    apt-get install -y --no-install-recommends \
        docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin iptables; \
    rm -rf /var/lib/apt/lists/*; \
    dockerd --version; \
    docker compose version; \
    docker buildx version

# minke-guest starts the daemon. No user and no entrypoint, as in the image for containers.
CMD ["bash"]
