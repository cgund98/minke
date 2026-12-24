# Run Claude in a container

In this tutorial you install Minke, sign Claude in, and have it write and run a small script inside a Docker container. At the end you have a commit on a branch of its own, and Claude has seen none of your other files.

You use Minke's own image, so there is nothing to configure.

You need:

- a Mac, and the Minke disk image from [Build the desktop app](../guides/build-desktop-app.md)
- [Docker Desktop](https://docs.docker.com/desktop/setup/install/mac-install/) or [OrbStack](https://orbstack.dev)
- a paid Claude plan, such as Pro or Max
- [Claude Code](https://code.claude.com/docs/en/setup) on your Mac. You only need it to make a token

## 1. Install Minke

Open the `.dmg` file, drag Minke to Applications, and start it. The window opens on **New session**, with "Choose a project" below the name.

Leave it open. The next steps are in a terminal.

## 2. Start Docker

Start Docker Desktop or OrbStack, and check that it answers:

```bash
docker run --rm hello-world
```

It prints "Hello from Docker!".

## 3. Give Claude a token

A container cannot see how Claude is signed in on your Mac. It gets a token of its own instead, from a file that you keep.

Make the token:

```bash
claude setup-token
```

A browser opens. Sign in, and go back to the terminal, which now shows a long token. Copy it, and save it from the clipboard:

```bash
mkdir -p ~/.minke/secrets && pbpaste | tr -d '[:space:]' > ~/.minke/secrets/claude-token && chmod 600 ~/.minke/secrets/claude-token
```

Check that something was saved, without showing it:

```bash
wc -c ~/.minke/secrets/claude-token
```

The number is around 100. If it is 0, copy the token again and repeat.

The token works for a year. Treat this file like a password: whoever has it can use your Claude plan. Minke stores only [where the file is](../reference/sandboxes/sandbox.md#signing-in).

## 4. Make a repository to practice in

Minke opens Git repositories that have at least one commit:

```bash
mkdir ~/hello-minke && cd ~/hello-minke
git init -b main
echo "# Hello Minke" > README.md
git add README.md
git commit -m "Add a README"
```

The last command says `1 file changed`. If Git asks who you are instead, run the two `git config` commands that it shows, and commit again.

## 5. Open it in Minke

1. In Minke, click **Choose a project**, and then **Open Folder…**.
2. Choose `hello-minke` in your home folder.

Below the name it now says: "Claude works in a container."

## 6. Start a session

1. Type `first-session` as the worktree name, and press Return.
2. Type this message, and press Return:

    ```text
    Create hello.py, a script that prints a greeting, and run it.
    ```

The first time, Docker downloads the image, about 250 MB. That can take a few minutes. Later sessions start in seconds.

Then Claude answers that it made `hello.py`, and what the script printed. It did not ask before it ran the script, because the container is what protects your Mac.

## 7. See where it ran

Click **Container** in the top right corner. The Environment window says "Running in a container". Open **What it can reach**: it lists the folders that Claude sees. Your home folder is not among them.

Your own copy of the repository has not changed either:

```bash
ls ~/hello-minke
```

It shows only `README.md`. Claude works in a copy for this session, a Git worktree, in `~/hello-minke/.minke/worktrees/first-session`.

## 8. Keep the result

1. Above the message box, click **Commit**. The Branch window opens, with a message filled in.
2. Click **Commit** there.

Before that click, the window looks like this, here with sample data and a larger change:

![The Branch window on the right, with the number of changed files, a commit message, and the Commit button](../images/commit.png)

The session now says "Committed, not pushed". The commit is on the branch `first-session`, also outside of Minke:

```bash
git -C ~/hello-minke log --oneline first-session
```

## 9. Clean up

1. In the menu **⋯** beside the session's name, choose **Delete session…**, and confirm. That removes the container and the worktree, and keeps the branch.
2. Remove the repository:

    ```bash
    rm -rf ~/hello-minke
    ```

Minke still lists `hello-minke` among the projects, because projects cannot be removed yet. Keep the token for your next session.

## If it did not work

| What you see | What to do |
| --- | --- |
| Docker does not answer | Start Docker, open the Environment window, and click **Check again** |
| "Claude is not signed in inside the sandbox" | The token file is missing. Repeat [step 3](#3-give-claude-a-token) |
| "has to hold the token and nothing else" | Something else was on the clipboard. Repeat [step 3](#3-give-claude-a-token) |
| The image could not be pulled | Check your internet connection, and try again in the Environment window |

## Where to go next

- [Use your own image in containers](../guides/own-container-image.md), when a project needs more than Git, Python, and curl.
- [Use your own image in VMs](../guides/own-vm-image.md), when Claude needs Docker.
- [Security](../concepts/security.md#what-an-agent-can-do) says what a container protects from, and what it does not.
