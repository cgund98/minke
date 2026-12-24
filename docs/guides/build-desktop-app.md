# Build the desktop app

Minke is pre-alpha: there is no download, and nothing is signed. You build the app yourself, on the Mac that you will use it on. At the end you have a `Minke.app` and a disk image to install it from.

This is for using Minke. To work on it, see [Run Minke](development.md).

## Install the tools

| Tool | Version | Get it |
| --- | --- | --- |
| Apple's command line tools | Any recent one | `xcode-select --install`. All of Xcode is not needed |
| Go | 1.26 or later | [go.dev/dl](https://go.dev/dl/), or `brew install go` |
| Rust | 1.95 or later | [rustup.rs](https://rustup.rs) |
| Node.js | 24 | [nodejs.org](https://nodejs.org/en/download) |
| pnpm | 10 or later | [pnpm.io](https://pnpm.io/installation), or `brew install pnpm` |

Open a new terminal, and check that each one answers:

```bash
xcode-select -p && go version && cargo --version && node --version && pnpm --version
```

If Rust is too old, run `rustup update stable`.

## Build it

1. Get the code:

    ```bash
    git clone https://github.com/cgund98/minke.git
    cd minke
    ```

2. Install the frontend's dependencies:

    ```bash
    cd frontend && pnpm install --frozen-lockfile && cd ..
    ```

    `make setup` does this too, and also downloads a browser for the tests, which you do not need.

3. Build:

    ```bash
    make build
    ```

    The first build compiles all Rust dependencies, which can take several minutes. Later ones are faster. A Finder window may open for a moment while the disk image is made. If macOS asks whether your terminal may control Finder, allow it.

The last lines name the two results:

```text
Finished 2 bundles at:
    …/frontend/src-tauri/target/release/bundle/macos/Minke.app
    …/frontend/src-tauri/target/release/bundle/dmg/Minke_0.1.0_aarch64.dmg
```

`aarch64` stands for Apple silicon. On an Intel Mac the name ends differently.

## Install it

1. Open the folder with the disk image:

    ```bash
    open frontend/src-tauri/target/release/bundle/dmg
    ```

2. Open the `.dmg` file, and drag Minke to Applications.
3. Eject the disk image, and start Minke from Applications. It opens on **New session**.

Next, [run Claude in a container](../tutorials/claude-in-a-container.md).

## Update it

1. Quit Minke.
2. In your checkout, run `git pull`, and then the last two steps of [Build it](#build-it) again.
3. Install the new app over the old one.

**An update can make Minke's database unusable.** Until the first release, its layout changes without a migration. If Minke fails to start or to load sessions after an update, quit it, and move its database out of the way:

```bash
mv ~/Library/Application\ Support/com.github.cgund98.minke/db ~/Desktop/minke-db-old
```

Minke then starts with no projects and no sessions. Your repositories, with their worktrees and branches, stay as they are.

## When something goes wrong

| What you see | What to do |
| --- | --- |
| `xcrun: error: invalid active developer path` | Run `xcode-select --install` |
| `command not found` for a tool that you installed | Open a new terminal. If that does not help, the tool's folder is not on your `PATH` |
| `error running bundle_dmg.sh` | Build only the app, with `cd frontend && pnpm tauri build --bundles app`, and drag `Minke.app` to Applications yourself |
| macOS says that Minke is damaged, or cannot be checked | The app came from another computer. macOS blocks unsigned apps that were downloaded or sent. Build it on this Mac |
| Minke opens, but says that the local API stopped | Read `~/Library/Logs/com.github.cgund98.minke/minke-api.log` |
