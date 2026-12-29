# Security

What protects the local API, and from whom.

## Who could call it

The API acts for the user. It listens on a loopback port, and "only on this computer" is weaker than it sounds: any web page the user visits can send requests to such a port.

So the API trusts nothing about where a request came from. It must be addressed to this computer, come from Minke's own window, and carry a secret that is new at every start. A development copy, started with `--dev`, asks for no secret: programs on this computer can use it, and so can those in a container, though not those in a VM. Each check covers a case the others miss. The exact rules are in [Local API](../reference/api/local-api.md#who-may-call-it).

## Why it never outlives the window

An API left running after a crash is something the user does not know is there. So the API stops when its connection to the shell closes, whatever the reason.

## What an agent can do

That depends on the session's [sandbox](../reference/sandboxes/sandbox.md).

**In a container,** an agent can change its worktree, and read the repository's history and what the project's [settings](../reference/sandboxes/sandbox-config.md) give it. It also sees the user's additions to Claude: skills, agents, commands, rules, output styles, and a copy of `CLAUDE.md`. It cannot see the user's other files. So it runs commands without asking for approval, and nobody looks at them first. It can still:

- use the network, including servers on this computer
- read the token that signs Claude in, and send it away. So it is a token of its own, which can be revoked, and not the user's sign-in
- write to the project's caches and Claude settings, which the project's other sessions use too

Servers in a container are [opened on this computer](../reference/sandboxes/sandbox.md#servers), for this computer only. As with any development server, every program here can reach them, and a page that one of them serves comes from the agent's code.

**The shells in the sidebar run where the agent does.** In a container or VM, an agent can change what a shell there runs, such as the project's scripts and the shell's own start files. So treat such a shell as the agent's place, and do not type a password into it. On this computer, a shell is the user's own, as in any terminal, and is under a label that says so. What programs print is drawn, and never becomes markup. They cannot write to the clipboard, and only `http` and `https` addresses become links.

A container shares the kernel of Docker's virtual machine with the user's other containers. It is a good fence, and not a perfect one.

**In a VM,** an agent sees the same folders, and has the internet and the token too. Three things are different:

- It has a kernel of its own, so a hole in the kernel does not lead to other sandboxes.
- It does not reach this computer's servers or the local network. That is refused outside of the VM.
- It can run Docker, and with that it is **as good as root in its VM**. So nothing that is only enforced inside counts. What is read-only is refused outside, and the worktree's `.git` file is [locked on this computer](../reference/sandboxes/sandbox.md#the-locked-git-file).

Its caches and Claude settings belong to its session alone.

**On this computer,** which the user or a project has to [choose](../reference/sandboxes/sandbox-config.md#the-file), for all sessions or [for one](../reference/sandboxes/sandbox.md#another-kind-of-sandbox), nothing is isolated. An agent runs as the user. It can read and change all that the user can, and reach the network.

There, what stands between an agent and the computer is the CLI's own rules and the user's approval of each call. Minke only tells the CLI to [ask before every shell command](../reference/agents/agent-runner.md#approvals), also one that the user's or the project's settings allow. The CLI enforces that, and not Minke. Hooks, MCP servers, and an `apiKeyHelper` that these settings name start without a question, **also those that a repository brings.** So start no session on this computer in a repository that you do not trust. That protects from mistakes one can see, not from a program that hides what it does. An approval for the session therefore covers only exactly the same call: a pattern that is a little too wide would approve what nobody has read.

**Git hooks run on the computer too.** Minke commits and pushes with the project's hooks, and an agent can change those. `.git/hooks` is read-only in a container or VM. But a project can keep its hooks in the worktree, as Husky does, and an agent can edit those. **That is a way out of the sandbox** which is still open. Look at changes to hooks before you commit.

**So does Git itself.** The settings of a repository can name programs, and an agent can make a repository inside of its worktree, or in place of a submodule. Git would start those programs when it looks for changes there. Minke's own Git [never enters such a repository](../reference/projects/branches.md#submodules), and does not follow a worktree's `.git` file that [names another place](../reference/projects/worktrees.md#conditions). Yours does: `git status` in a terminal, an editor that shows changes, and a hook that calls Git. Look for a `.git` that you do not know before you use other tools in a worktree.

The API's token does not reach agents. But on this computer they run as the same user, so nothing keeps them from looking for it.

**In the [project's own folder](../reference/projects/projects.md#in-the-project-folder),** which is always on this computer, an agent also works beside changes that nobody has committed, and next to the worktrees of other sessions. What it overwrites there is gone.

## What a repository can do

A project's `.minke/sandbox.toml` comes with the repository, and names an image and commands. It can also ask to work without a container. Either counts only after the user has [approved](../reference/sandboxes/sandbox-config.md#approval) that exact content.

It cannot say which program is Claude's CLI on this computer. That is a [setting of the user](../reference/sandboxes/sandbox-config.md#the-path-of-claude-code), and an error in a project's file, approved or not.

## What a path can reach

The window can ask for any [file](../reference/projects/files.md) of a worktree by its path, and paths come from what an agent writes. An agent can also put a link in the worktree that leads to a private file elsewhere, and get a person to open it.

So the API opens files through Go's `os.Root`, which the system holds to one folder. It refuses `..`, full paths, and links that lead outside. Checking the text of a path would miss the links. A link with a full path is refused even if it leads back inside.

The shell checks too, before it [opens a file in an editor](../reference/projects/worktrees.md#open-in-another-app): it follows every link, and refuses a file that is not in the worktree.

A picture in what Claude writes is drawn only if it is in the worktree. One on the web stays a link: loading it would send its address, in which an agent could put anything, without a click.

Text of a file never becomes markup. The Markdown parser returns data, and the page that shows it also holds the API's token. A Mermaid diagram is made from such text, so it is drawn at Mermaid's strict level and shown as an image from memory: no script in it runs, and nothing in it loads or links. Mermaid itself does run in the page.

## What a skill can show

A skill goes to a sandbox with the **whole folder around its `SKILL.md`**, so one placed in a big folder shows all of it. A setting names a folder of skills, and only the folders of the skills found in it are mounted, not the listed folder itself. The user or a repository names it, so Minke checks the real folder, after links, also for each skill found, and refuses the places that would show too much: the top folder, the home folder itself, Minke's own files, a session's worktree, a folder that holds projects, and the folders where credentials are kept. The project's own file also cannot name a path that leaves the project. The folders are mounted read-only. A folder with very many files is only a warning, since a skill may hold many references. The [list of refused paths](../reference/sandboxes/sandbox-config.md#refused-paths) is checked when a line is written and at each start, so a link that was moved later is found.

A project's `skills` and `agents` are part of what [approval](../reference/sandboxes/sandbox-config.md#approval) shows: a pull request could add a line, and a skill is text that Claude follows. An agent file is text that Claude follows too, and its frontmatter can name hooks and servers that run inside the sandbox. Only the file itself is mounted, so one placed in a big folder shows nothing else of it, and the same places are refused as for skills.

## What a person attaches

An [attached file](../reference/agents/attachments.md) can come from anywhere, and hold instructions. An agent may follow them, as it may those in any file it reads.

A message names attachments by their IDs. A path from the client would let it hand any file of the computer to an agent. An agent can write into its own transcript, from which the chat reads the paths back, so nothing opens those. A file is found by its ID, in the folder of its session only.

The window gets the bytes of images only, under their real type, and other files as text in JSON. It draws images from memory, so an attached page or SVG never runs. Pictures that an agent made are served by the same rules.

A container or VM cannot change the copies. On this computer an agent can, as it can everything else.

## Code reviews

Minke holds no sign-in for the review host. It runs the person's own `gh` on this computer, never in a sandbox, so a stolen database or log gives nobody access.

**Comments are written by strangers, and an agent acts on what it reads.** So nothing goes to the agent by itself. The person picks each item, and those by people outside the project are marked and start unticked. In the message, feedback is data in a tag of its own that no comment can close. That lowers the risk, and does not remove it: an agent may still do what a comment says.

A repository's [template](../reference/projects/code-reviews.md#creating) for descriptions goes into the instructions of the Claude that fills it in, and an agent can change that file. That Claude has no tools, and a person reads what it wrote before it is posted. The file is read through `os.Root` too, because its text reaches the sandbox.

## Rejected alternatives

- **Approvals in a container or VM.** The sandbox already keeps an agent from the computer. Who is asked about everything soon approves without reading. What an agent may do there, it could also do from inside a program that was approved.
- **Storing Claude's token.** Minke would have to protect it. The user keeps the file, and Minke knows its path.
- **The Docker of this computer for an agent.** Who can use it can read and change every file of the user. A VM has its own instead.
- **A container when no VM can start.** The user chose the stronger fence, and would not notice.
- **The user's `~/.claude` in the sandbox.** An agent could plant a hook there, which then runs outside.
- **Signing in to the review host from Minke.** It would have to keep a token safe, and renew it. `gh` does both already.
- **The token in an environment variable or argument.** Other processes can read arguments, and the API's child processes would inherit the environment.
- **Markdown as HTML, with a sanitizer.** One mistake in it would let a file run code in Minke's window.
- **A fixed port.** It can be taken, and two copies could not run.
- **Stopping the API with the Tauri shell plugin.** It can only kill, which leaves no time to clean up.
