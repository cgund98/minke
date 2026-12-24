//! Opens a worktree, or a file in it, in another app of this computer.
//!
//! An editor is started through the program inside its app. That works without the editor's
//! "install the shell command" step, and shows a file in the window of its worktree.

use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::time::Duration;

use tokio::process::Command;
use tokio::time::timeout;

/// How long an app has to say that it cannot open something. One that still runs has opened.
const START_TIMEOUT: Duration = Duration::from_secs(10);

/// An app that can open a worktree, in the order of the menus.
#[derive(Clone, Copy, Debug, PartialEq, serde::Deserialize, serde::Serialize)]
#[serde(rename_all = "kebab-case")]
pub enum App {
    Vscode,
    VscodeInsiders,
    Cursor,
    Zed,
    Finder,
}

struct Editor {
    app: App,
    name: &'static str,
    bundle: &'static str,
    /// The program inside the bundle that takes paths.
    program: &'static str,
}

const EDITORS: [Editor; 4] = [
    Editor {
        app: App::Vscode,
        name: "VS Code",
        bundle: "Visual Studio Code.app",
        program: "Contents/Resources/app/bin/code",
    },
    Editor {
        app: App::VscodeInsiders,
        name: "VS Code Insiders",
        bundle: "Visual Studio Code - Insiders.app",
        program: "Contents/Resources/app/bin/code-insiders",
    },
    Editor {
        app: App::Cursor,
        name: "Cursor",
        bundle: "Cursor.app",
        program: "Contents/Resources/app/bin/cursor",
    },
    Editor {
        app: App::Zed,
        name: "Zed",
        bundle: "Zed.app",
        program: "Contents/MacOS/cli",
    },
];

/// The apps that are on this computer now. Finder always is.
#[tauri::command]
pub async fn installed_apps() -> Vec<App> {
    let folders = app_folders();
    EDITORS
        .iter()
        .filter(|editor| program_in(&folders, editor).is_some())
        .map(|editor| editor.app)
        .chain([App::Finder])
        .collect()
}

/// Opens a folder in an app, or a file of that folder. The file's path starts at the folder.
#[tauri::command]
pub async fn open_in(app: App, folder: String, file: Option<String>) -> Result<(), String> {
    let folder = Path::new(&folder);
    let file = file.map(|file| file_inside(folder, &file)).transpose()?;
    if !folder.is_absolute() || !folder.is_dir() {
        return Err("The folder is not there.".to_owned());
    }
    let Some(editor) = EDITORS.iter().find(|editor| editor.app == app) else {
        let mut finder = Command::new("/usr/bin/open");
        finder.args(finder_arguments(folder, file.as_deref()));
        return run(finder, "Finder", START_TIMEOUT).await;
    };
    let program = program_in(&app_folders(), editor)
        .ok_or_else(|| format!("{} is not installed.", editor.name))?;
    let mut command = Command::new(program);
    command.args(editor_arguments(editor, folder, file.as_deref())?);
    run(command, editor.name, START_TIMEOUT).await
}

/// Finder shows a folder instead of opening it, because opening one whose name ends in `.app`
/// would run it.
fn finder_arguments<'a>(folder: &'a Path, file: Option<&'a Path>) -> [&'a Path; 2] {
    [Path::new("-R"), file.unwrap_or(folder)]
}

fn editor_arguments<'a>(
    editor: &Editor,
    folder: &'a Path,
    file: Option<&'a Path>,
) -> Result<Vec<&'a Path>, String> {
    // VS Code and its forks would load the folders that such a file names, which can be anywhere.
    let is_workspace = file
        .and_then(Path::extension)
        .is_some_and(|extension| extension.eq_ignore_ascii_case("code-workspace"));
    if is_workspace && editor.app != App::Zed {
        return Err(format!(
            "{} would open this file as a workspace. Open the worktree instead.",
            editor.name
        ));
    }
    Ok([folder].into_iter().chain(file).collect())
}

/// The full path of a file. The agent writes the worktree, so a link there can lead to a private
/// file elsewhere.
fn file_inside(folder: &Path, file: &str) -> Result<PathBuf, String> {
    let path = folder.join(file);
    match (folder.canonicalize(), path.canonicalize()) {
        (Ok(folder), Ok(real)) if real.starts_with(&folder) && real.is_file() => Ok(path),
        (Ok(folder), Ok(real)) if !real.starts_with(&folder) => {
            Err("The file is outside of the worktree.".to_owned())
        }
        _ => Err("The file is not there.".to_owned()),
    }
}

/// Where apps are looked for. Not with Spotlight: it also finds an app that a repository brings
/// along, which only pretends to be an editor.
fn app_folders() -> Vec<PathBuf> {
    let mut folders = vec![PathBuf::from("/Applications")];
    if let Some(home) = std::env::home_dir() {
        folders.push(home.join("Applications"));
    }
    folders
}

fn program_in(folders: &[PathBuf], editor: &Editor) -> Option<PathBuf> {
    folders
        .iter()
        .map(|folder| folder.join(editor.bundle).join(editor.program))
        .find(|program| program.is_file())
}

/// Starts a program. One that takes long is left to go on.
async fn run(mut command: Command, name: &str, limit: Duration) -> Result<(), String> {
    let problem = || format!("{name} could not be opened.");
    let mut child = command
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|_| problem())?;
    match timeout(limit, child.wait()).await {
        Ok(Ok(status)) if !status.success() => Err(problem()),
        Ok(Err(_)) => Err(problem()),
        _ => Ok(()),
    }
}

#[cfg(test)]
mod tests {
    use std::fs;

    use super::*;

    /// An empty folder of its own for each test.
    fn folder(name: &str) -> PathBuf {
        let folder =
            std::env::temp_dir().join(format!("minke-open-in-{}-{name}", std::process::id()));
        let _ = fs::remove_dir_all(&folder);
        fs::create_dir_all(&folder).unwrap();
        folder
    }

    #[test]
    fn only_files_inside_the_folder_are_opened() {
        let root = folder("files");
        let worktree = root.join("worktree");
        fs::create_dir_all(worktree.join("src")).unwrap();
        fs::write(worktree.join("src/a.ts"), "").unwrap();
        fs::write(root.join("private"), "").unwrap();
        std::os::unix::fs::symlink(root.join("private"), worktree.join("link")).unwrap();
        std::os::unix::fs::symlink("src/a.ts", worktree.join("inside")).unwrap();

        for right in ["src/a.ts", "inside"] {
            assert_eq!(file_inside(&worktree, right).unwrap(), worktree.join(right));
        }
        for outside in ["link", "../private", "/etc/hosts"] {
            assert_eq!(
                file_inside(&worktree, outside).unwrap_err(),
                "The file is outside of the worktree.",
                "{outside}"
            );
        }
        for missing in ["none", "src"] {
            assert_eq!(
                file_inside(&worktree, missing).unwrap_err(),
                "The file is not there.",
                "{missing}"
            );
        }
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn only_folders_that_are_there_are_opened() {
        for wrong in ["-a", "tmp", "/minke-test/none", "https://example.com"] {
            let opened =
                tauri::async_runtime::block_on(open_in(App::Finder, wrong.to_owned(), None));
            assert_eq!(opened.unwrap_err(), "The folder is not there.", "{wrong}");
        }
    }

    #[test]
    fn an_editor_is_found_by_the_program_in_its_app() {
        let apps = folder("apps");
        let zed = &EDITORS[3];
        assert_eq!(program_in(std::slice::from_ref(&apps), zed), None);

        let program = apps.join("Zed.app/Contents/MacOS/cli");
        fs::create_dir_all(program.parent().unwrap()).unwrap();
        fs::write(&program, "").unwrap();
        let folders = [apps.join("none"), apps.clone()];
        assert_eq!(program_in(&folders, zed), Some(program));
        assert_eq!(program_in(&folders, &EDITORS[0]), None);
        fs::remove_dir_all(apps).unwrap();
    }

    #[test]
    fn finder_shows_and_never_opens() {
        let (folder, file) = (Path::new("/w/x.app"), Path::new("/w/x.app/a"));
        assert_eq!(finder_arguments(folder, None), [Path::new("-R"), folder]);
        assert_eq!(
            finder_arguments(folder, Some(file)),
            [Path::new("-R"), file]
        );
    }

    #[test]
    fn an_editor_gets_the_worktree_and_the_file() {
        let (vscode, zed) = (&EDITORS[0], &EDITORS[3]);
        let (folder, file) = (Path::new("/w"), Path::new("/w/a.ts"));
        assert_eq!(editor_arguments(vscode, folder, None).unwrap(), [folder]);
        assert_eq!(
            editor_arguments(vscode, folder, Some(file)).unwrap(),
            [folder, file]
        );

        let workspace = Path::new("/w/a.Code-Workspace");
        assert!(editor_arguments(vscode, folder, Some(workspace)).is_err());
        assert!(editor_arguments(zed, folder, Some(workspace)).is_ok());
    }

    #[test]
    fn a_program_that_fails_is_reported_and_a_slow_one_goes_on() {
        let run = |program: &str, argument: &str, limit: Duration| {
            let mut command = Command::new(program);
            command.arg(argument);
            tauri::async_runtime::block_on(run(command, "Zed", limit))
        };
        assert_eq!(run("/usr/bin/true", "", START_TIMEOUT), Ok(()));
        for wrong in ["/usr/bin/false", "/minke-test/none"] {
            assert_eq!(
                run(wrong, "", START_TIMEOUT).unwrap_err(),
                "Zed could not be opened."
            );
        }

        let started = std::time::Instant::now();
        assert_eq!(run("/bin/sleep", "5", Duration::from_millis(50)), Ok(()));
        assert!(started.elapsed() < Duration::from_secs(4));
    }

    #[test]
    fn apps_have_the_names_that_the_page_uses() {
        let apps = [
            App::Vscode,
            App::VscodeInsiders,
            App::Cursor,
            App::Zed,
            App::Finder,
        ];
        assert_eq!(
            serde_json::to_string(&apps).unwrap(),
            r#"["vscode","vscode-insiders","cursor","zed","finder"]"#
        );
    }
}
