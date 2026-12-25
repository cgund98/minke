# Use your own image in VMs

Build an image from a Dockerfile, and have a project's [VMs](../reference/sandboxes/sandbox.md#vms) start from it. No registry is needed.

VMs do not see the images that Docker has, so they get a file. For containers it is simpler: see [Use your own image in containers](own-container-image.md).

## Set up VMs

Do this once per computer. You need a Mac with Apple silicon, Docker to build the image, and [Claude's token](../reference/sandboxes/sandbox.md#signing-in) in its file.

1. In your checkout of Minke, fetch the program that runs VMs, 37 MB. The packaged app does not bring it yet:

    ```bash
    make microvm-runtime
    ```

2. In Minke, open **Settings**, and choose your project under **Projects**. Under **New sessions work in**, **MicroVM** can now be chosen. If it cannot, the reason is beside it.

To see a VM work before you build an image, choose it, click **Save**, and start a session. It downloads Minke's own image, about 350 MB.

## Build it

1. Write a Dockerfile in a small folder of its own, such as `sandbox/Dockerfile`, and commit it. Start from Minke's [image for VMs](../reference/sandboxes/sandbox.md#the-image-for-vms), which has Claude Code, Docker, Python, and curl in it:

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

    On this first build, Docker creates the folder `.minke/images`. Settings shows this command with your path, to copy.

3. In Settings, under the project's name, choose **MicroVM**, type `.minke/images/agent.tar` under **Image file for VMs**, and click **Save**. Settings then says which image is in the file.

    Or write it to `.minke/sandbox.toml` yourself, and [approve](../reference/sandboxes/sandbox-config.md#approval) it on the new-session screen:

    ```toml
    runtime = "microvm"
    image_archive = ".minke/images/agent.tar"
    ```

4. Start a session, and ask Claude for `node --version` and `docker version`. Sessions that began in a container stay there.

The Environment window names the image under **VM**, as `minke-local/…`, and says whether Docker runs.

## Change it

Edit the Dockerfile, and build again to the same file. Nothing has to be changed in Settings. Each session gets a new VM the next time Claude starts in it. Its worktree, its conversation, and its Docker images stay. What was installed by hand is lost, and `setup` runs again.

## What the image needs

- `/bin/sh`, `git`, and `claude` on its `PATH`. Without Docker in it, the VM works, but the agent has no Docker.
- Tools in a folder that everybody can read, such as `/usr/local`. Programs run as you, not as root.
- The processor of your computer.

The image's variables count. Its `USER`, `ENTRYPOINT`, and `CMD` do not.

## Share it

Do not commit the file: Minke [refuses it](../reference/sandboxes/sandbox-config.md#approval). In `.minke/`, Git ignores it once the project has had a session, unless you [changed the rules](../reference/projects/worktrees.md#where-they-are). Commit the Dockerfile and the settings. Whoever has no file yet gets an error with the command that builds it. Or push the image to a registry, and use `image`.

`docker save acme/agent:dev -o .minke/images/agent.tar` works as well.

The image is then on the disk up to three times: in Docker, in the file, and for the VMs. The file has to stay. `docker builder prune` clears what Docker keeps of builds.
