# Use your own image in containers

Build an image with the tools that a project needs, and have its [containers](../reference/sandboxes/sandbox.md#containers) start from it. No registry is needed: containers use the images that your Docker has.

You need a session that works with the default image. [Run Claude in a container](../tutorials/claude-in-a-container.md) gets you there. For VMs, see [Use your own image in VMs](own-vm-image.md).

## Build it

1. Write a Dockerfile in a small folder of its own, such as `sandbox/Dockerfile` in the project. Start from Minke's [image](../reference/sandboxes/sandbox.md#the-image), which has Claude Code, Git, Python, and curl in it. This one adds Node.js:

    ```dockerfile
    FROM cgundlach13/minke-docker-agent:0.2.0
    RUN apt-get update \
        && apt-get install -y --no-install-recommends nodejs npm \
        && rm -rf /var/lib/apt/lists/*
    ```

2. Build it from the project's folder, with a name and a tag of your choice:

    ```bash
    docker build -t acme/agent:1 sandbox
    ```

3. Check it as Minke will use it, as you and not as root:

    ```bash
    docker run --rm --user "$(id -u):$(id -g)" acme/agent:1 sh -c 'git --version && claude --version && node --version'
    ```

    It prints three versions.

## Use it

1. In Minke, open **Settings**, and choose the project under **Projects**.
2. Type `acme/agent:1` under **Image**, and click **Save**.
3. Start a session, and ask Claude for `node --version`. The Environment window names the image under **Container**.

Settings writes this to `.minke/sandbox.toml` in the project. You can also write it yourself, and then [approve](../reference/sandboxes/sandbox-config.md#approval) it on the new-session screen:

```toml
image = "acme/agent:1"
```

To use the image in all projects that name none, set it in Settings under **Sandbox** instead.

## Change it

1. Edit the Dockerfile, and build it with a **new tag**, such as `acme/agent:2`.
2. Put the new tag in Settings.

New sessions use it at once. An existing one gets a new container the next time Claude starts in it, or now, with **Rebuild…** under **Container** in the Environment window. The worktree and the conversation stay. What was installed by hand is lost, and `setup` runs again.

Do not build again under the old tag: Minke compares names, and does not notice. A session may then also say that the image of its sandbox was deleted. **Rebuild…** fixes that.

## Start from another image

Any Linux image works that has what is listed below. This one starts from the official Node.js image, and adds the rest:

```dockerfile
FROM node:24-trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl git \
    && rm -rf /var/lib/apt/lists/* \
    && npm install -g @anthropic-ai/claude-code
ENV DISABLE_AUTOUPDATER=1 LANG=C.UTF-8
```

You then keep Claude Code up to date yourself.

## What the image needs

- `/bin/sh`, `git`, and `claude` on its `PATH`.
- Tools in a folder that everybody can read, such as `/usr/local`. Programs run as you, not as root, with the home `/home/minke`. What an installer puts in `/root` is out of reach.
- The processor of your computer. `docker build` does that by itself.

The image's variables count. Its `USER`, `ENTRYPOINT`, and `CMD` do not. Do not put secrets in it: Claude can read them.

What belongs to the project and not to its tools, such as `pnpm install`, goes in [`setup`](../reference/sandboxes/sandbox-config.md#the-file) instead.

## Share it

Commit the Dockerfile and `.minke/sandbox.toml`. Others then have two ways to get the image:

- **Build it,** with the command above. Until they have, the session says that this computer does not have the image.
- **Pull it from a registry.** Push it there, and use its full name as `image`. Minke pulls it when it is missing, but without credentials. From a private registry, each person runs `docker pull` first.

If some of you have Apple silicon and others do not, build the image that you push for both kinds of processor: `docker buildx build --platform linux/arm64,linux/amd64 --push -t <name> sandbox`.
