//! What the UI may ask of the shell.

use tauri::{AppHandle, State, WebviewWindow};
use tauri_plugin_dialog::DialogExt;
use tokio::sync::oneshot;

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
