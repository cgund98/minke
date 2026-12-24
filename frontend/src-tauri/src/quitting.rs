//! Quitting stops every agent and every shell. So the UI is asked first, which knows what
//! would be cut off and asks the person.
//!
//! macOS does not let Tauri hold back the Quit command of the system. So the menu has one of
//! Minke's own. Quit in the Dock, logging out, and SIGTERM still end the app at once.

use std::sync::atomic::{AtomicBool, Ordering};

use tauri::menu::{Menu, MenuItem, MenuItemKind};
use tauri::{AppHandle, Emitter, Manager, Runtime};

const REQUESTED_EVENT: &str = "quit-requested";
const MENU_ITEM: &str = "quit";

#[derive(Default)]
pub struct Quitting {
    /// The UI has been asked, and has not said to stay.
    asked: AtomicBool,
}

impl Quitting {
    /// Says whether to ask the UI. The second time in a row it is not asked, because its page
    /// may hang.
    fn should_ask(&self) -> bool {
        !self.asked.swap(true, Ordering::SeqCst)
    }

    /// Forgets that the UI was asked: the person stays.
    pub fn stay(&self) {
        self.asked.store(false, Ordering::SeqCst);
    }
}

/// Asks the UI, which then calls the command `quit` or `stay`.
pub fn request<R: Runtime>(app: &AppHandle<R>) {
    if !app.state::<Quitting>().should_ask() || app.emit(REQUESTED_EVENT, ()).is_err() {
        return app.exit(0);
    }
    // The question has to be seen.
    for window in app.webview_windows().values() {
        if window.is_minimized().unwrap_or(false) {
            let _ = window.unminimize();
        }
    }
}

/// The usual menu, with a Quit command that asks.
pub fn menu<R: Runtime>(app: &AppHandle<R>) -> tauri::Result<Menu<R>> {
    let menu = Menu::default(app)?;
    if cfg!(target_os = "macos")
        && let Some(MenuItemKind::Submenu(minke)) = menu.items()?.first()
    {
        // The last one is the system's Quit.
        let name = &app.package_info().name;
        let quit = MenuItem::with_id(app, MENU_ITEM, format!("Quit {name}"), true, Some("Cmd+Q"))?;
        minke.remove_at(minke.items()?.len() - 1)?;
        minke.append(&quit)?;
    }
    Ok(menu)
}

pub fn is_quit(event: &tauri::menu::MenuEvent) -> bool {
    event.id() == MENU_ITEM
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn asks_once_until_the_person_stays() {
        let quitting = Quitting::default();
        assert!(quitting.should_ask());
        assert!(
            !quitting.should_ask(),
            "a page that hangs is not waited for"
        );
        quitting.stay();
        assert!(quitting.should_ask());
    }
}
