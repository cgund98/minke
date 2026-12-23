//! What the UI may ask of the shell.

use tauri::{AppHandle, State};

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
