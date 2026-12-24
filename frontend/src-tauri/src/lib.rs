//! The desktop shell. It owns the window, OS features, and the lifetime of the
//! Go API that runs beside it. Projects, sessions, and git belong to the API.

mod commands;
mod open_in;
mod quitting;
mod sidecar;

use tauri::{Manager, RunEvent, WindowEvent};

pub fn run() {
    tauri::Builder::default()
        .plugin(tauri_plugin_dialog::init())
        .plugin(tauri_plugin_shell::init())
        .manage(sidecar::Sidecar::default())
        .manage(quitting::Quitting::default())
        .menu(quitting::menu)
        .on_menu_event(|app, event| {
            if quitting::is_quit(&event) {
                quitting::request(app);
            }
        })
        .on_window_event(|window, event| {
            // Closing the only window quits.
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                quitting::request(window.app_handle());
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::api_connection,
            commands::restart_api,
            commands::choose_folder,
            commands::show_in_finder,
            commands::open_server,
            commands::open_in_browser,
            commands::quit,
            commands::stay,
            open_in::installed_apps,
            open_in::open_in
        ])
        .setup(|app| {
            sidecar::start(app.handle());
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("the Tauri configuration is valid")
        .run(|app, event| {
            if let RunEvent::Exit = event {
                tauri::async_runtime::block_on(app.state::<sidecar::Sidecar>().stop());
            }
        });
}
