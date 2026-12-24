//! What the UI may ask of the shell.

use std::path::Path;
use std::process::Command;

use tauri::{AppHandle, State, Url, WebviewWindow};
use tauri_plugin_dialog::DialogExt;
use tokio::sync::oneshot;

use crate::quitting::Quitting;
use crate::sidecar::{self, Connection, Sidecar};

/// Waits for the API and returns its address and token.
#[tauri::command]
pub async fn api_connection(sidecar: State<'_, Sidecar>) -> Result<Connection, String> {
    sidecar.connection().await
}

/// Starts the API again. Does nothing unless it has failed.
#[tauri::command]
pub fn restart_api(app: AppHandle) {
    sidecar::start(&app);
}

/// Quits, without asking.
#[tauri::command]
pub fn quit(app: AppHandle) {
    app.exit(0);
}

/// The person does not want to quit after all.
#[tauri::command]
pub fn stay(quitting: State<'_, Quitting>) {
    quitting.stay();
}

/// Shows the system's folder picker. Returns nothing when the person cancels it.
#[tauri::command]
pub async fn choose_folder(window: WebviewWindow) -> Result<Option<String>, String> {
    let (send, chosen) = oneshot::channel();
    window
        .dialog()
        .file()
        .set_parent(&window)
        .set_title("Open Folder")
        .pick_folder(move |folder| {
            // Nobody listens any more when the page has reloaded.
            let _ = send.send(folder);
        });
    let Some(folder) = chosen
        .await
        .map_err(|_| "The folder picker closed unexpectedly.")?
    else {
        return Ok(None);
    };
    let path = folder.into_path().map_err(|error| error.to_string())?;
    match path.to_str() {
        Some(path) => Ok(Some(path.to_owned())),
        None => Err("The folder's path has characters that Minke cannot read.".to_owned()),
    }
}

/// Shows a file in Finder. It does not open the file: an agent may have made it, and opening could
/// run it.
#[tauri::command]
pub async fn show_in_finder(path: String) -> Result<(), String> {
    open(&finder_arguments(&path)?, "Finder could not show the file.")
}

fn finder_arguments(path: &str) -> Result<[&str; 2], String> {
    if !Path::new(path).is_absolute() || !Path::new(path).is_file() {
        return Err("The file is not there.".to_owned());
    }
    Ok(["-R", path])
}

/// Opens a port of this computer in the person's browser.
#[tauri::command]
pub async fn open_server(port: u16) -> Result<(), String> {
    open(
        &[&format!("http://localhost:{port}")],
        "The browser could not be opened.",
    )
}

fn open(arguments: &[&str], problem: &str) -> Result<(), String> {
    match Command::new("/usr/bin/open").args(arguments).output() {
        Ok(output) if output.status.success() => Ok(()),
        _ => Err(problem.to_owned()),
    }
}

/// Shows a page in the person's browser. The address comes from a review host or from a program in
/// a terminal, so nothing but a web page is opened: another scheme could start any app.
#[tauri::command]
pub async fn open_in_browser(url: String) -> Result<(), String> {
    open(&[&web_page(&url)?], "The browser could not be opened.")
}

fn web_page(url: &str) -> Result<String, String> {
    match Url::parse(url) {
        Ok(url) if ["http", "https"].contains(&url.scheme()) && url.has_host() => Ok(url.into()),
        _ => Err("Minke opens only web pages.".to_owned()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_files_that_are_there_are_shown() {
        let program = std::env::current_exe().unwrap();
        let program = program.to_str().unwrap();
        assert_eq!(finder_arguments(program).unwrap(), ["-R", program]);
        for wrong in ["-a", "/", "/minke-test/none", "https://example.com"] {
            assert!(finder_arguments(wrong).is_err(), "{wrong}");
        }
    }

    #[test]
    fn opens_only_web_pages() {
        assert!(web_page("https://github.com/acme/app/pull/1").is_ok());
        assert!(web_page("http://localhost:5173/").is_ok());
        for url in [
            "file:///etc/passwd",
            "javascript:alert(1)",
            "-a Calculator",
            "",
        ] {
            assert!(web_page(url).is_err(), "{url}");
        }
    }
}
