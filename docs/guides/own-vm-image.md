# Use your own image in VMs

Build an image from a Dockerfile, and have a project's [VMs](../reference/sandbox.md#vms) start from it. No registry is needed.

For [containers](../reference/sandbox.md#containers) it is simpler: run `docker build -t acme/agent:dev sandbox`, and set `image = "acme/agent:dev"`. VMs do not see the images that Docker has, so they get a file.

## Build it

1. Write a Dockerfile in a small folder of its own, such as `sandbox/Dockerfile`, and commit it. Start from Minke's [image for VMs](../reference/sandbox.md#the-image-for-vms), which has Claude Code, Docker, Python, and curl in it:

    ```dockerfile
    FROM cgundlach13/minke-vm-agent:0.1.0
    RUN apt-get update \
        && apt-get install -y --no-install-recommends nodejs npm \
        && rm -rf /var/lib/apt/lists/*
    ```

2. Build it into a file, from the project's folder:

    ```bash
    docker buildx build --platform linux/arm64 --output type=docker,dest=.minke/images/agent.tar sandbox
    ```

    Settings shows this command with your path, to copy.

3. Name the file in `.minke/sandbox.toml`, or in Settings under the project's name:

    ```toml
    runtime = "microvm"
    image_archive = ".minke/images/agent.tar"
    ```

4. Start a session.

To change the image, edit the Dockerfile and build again. Each session gets a new VM the next time Claude starts in it. Its worktree, its conversation, and its Docker images stay. What was installed by hand is lost, and `setup` runs again.

## What the image needs

- `/bin/sh`, `git`, and `claude` on its `PATH`. Without Docker in it, the VM works, but the agent has no Docker.
- Tools in a folder that everybody can read, such as `/usr/local`. Programs run as you, not as root.
- The processor of your computer.

The image's variables count. Its `USER`, `ENTRYPOINT`, and `CMD` do not.

## Share it

Do not commit the file: Minke [refuses it](../reference/sandbox-config.md#approval). In `.minke/`, Git ignores it once the project has had a session. Commit the Dockerfile and the settings. Whoever has no file yet gets an error with the command that builds it. Or push the image to a registry, and use `image`.

`docker save acme/agent:dev -o .minke/images/agent.tar` works as well.

The image is then on the disk up to three times: in Docker, in the file, and for the VMs. The file has to stay. `docker builder prune` clears what Docker keeps of builds.
