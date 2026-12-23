//! Runs `minke-api` and speaks its line protocol, which is documented in
//! `backend/internal/sidecar`.

use std::path::PathBuf;
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tauri::async_runtime::Receiver;
use tauri::{AppHandle, Emitter, Manager};
use tauri_plugin_shell::ShellExt;
use tauri_plugin_shell::process::{CommandChild, CommandEvent};
use tokio::sync::watch;
use tokio::time::timeout;

const START_TIMEOUT: Duration = Duration::from_secs(15);
/// Longer than the time the API gives itself to stop.
const STOP_TIMEOUT: Duration = Duration::from_secs(10);
const STOPPED_EVENT: &str = "api-stopped";

/// Where the API listens, and the token it expects.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct Connection {
    origin: String,
    token: String,
}

#[derive(Clone, Debug)]
enum State {
    /// Not running. The reason is a sentence the user can read.
    Stopped(String),
    Starting,
    Ready(Connection),
}

/// The one API process. Tauri manages this value.
pub struct Sidecar {
    state: watch::Sender<State>,
    child: Mutex<Option<CommandChild>>,
}

impl Default for Sidecar {
    fn default() -> Self {
        Self {
            state: watch::Sender::new(State::Stopped("The local API has not started.".into())),
            child: Mutex::new(None),
        }
    }
}

impl Sidecar {
    /// Waits until the API is ready or has failed.
    pub async fn connection(&self) -> Result<Connection, String> {
        let mut state = self.state.subscribe();
        let settled = state
            .wait_for(|state| !matches!(state, State::Starting))
            .await
            .map_err(|err| err.to_string())?;
        match &*settled {
            State::Ready(connection) => Ok(connection.clone()),
            State::Stopped(reason) => Err(reason.clone()),
            State::Starting => unreachable!("wait_for skips this state"),
        }
    }

    /// Asks the API to stop, and kills it if it takes too long. The plugin can
    /// only kill, which would leave the API no time to clean up.
    pub async fn stop(&self) {
        let Some(mut child) = self.child().take() else {
            return;
        };
        let mut state = self.state.subscribe();
        let asked = child.write(b"{\"event\":\"shutdown\"}\n").is_ok();
        let stopped = state.wait_for(|state| matches!(state, State::Stopped(_)));
        if !asked || timeout(STOP_TIMEOUT, stopped).await.is_err() {
            eprintln!("minke-api did not stop in time; killing it");
            let _ = child.kill();
        }
    }

    fn child(&self) -> MutexGuard<'_, Option<CommandChild>> {
        self.child.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Moves to `Starting`. False when the API is already starting or running.
    fn claim(&self) -> bool {
        self.state.send_if_modified(|state| {
            let stopped = matches!(state, State::Stopped(_));
            if stopped {
                *state = State::Starting;
            }
            stopped
        })
    }
}

/// Starts the API unless it is already starting or running. The outcome arrives
/// through [`Sidecar::connection`].
pub fn start(app: &AppHandle) {
    let sidecar = app.state::<Sidecar>();
    if !sidecar.claim() {
        return;
    }
    match spawn(app) {
        Ok((events, child, token)) => {
            *sidecar.child() = Some(child);
            tauri::async_runtime::spawn(supervise(app.clone(), events, token));
        }
        Err(reason) => {
            sidecar.state.send_replace(State::Stopped(format!(
                "The local API could not start: {reason}"
            )));
        }
    }
}

type Spawned = (Receiver<CommandEvent>, CommandChild, String);

fn spawn(app: &AppHandle) -> Result<Spawned, String> {
    let token = new_token()?;
    let (log_name, origin) = if tauri::is_dev() {
        ("minke-api-dev.log", "http://localhost:1440")
    } else if cfg!(windows) {
        ("minke-api.log", "http://tauri.localhost")
    } else {
        ("minke-api.log", "tauri://localhost")
    };
    let log = app
        .path()
        .app_log_dir()
        .map_err(|err| err.to_string())?
        .join(log_name);
    let app_path = app_path(app)?;

    let (events, mut child) = app
        .shell()
        .sidecar("minke-api")
        .map_err(|err| err.to_string())?
        .args(["--allow-origin", origin, "--log-file"])
        .arg(log)
        .arg("--app-path")
        .arg(app_path)
        .spawn()
        .map_err(|err| err.to_string())?;

    // Over stdin, because the environment and the arguments of a process can be
    // read by others and are inherited by what it starts.
    let hello = serde_json::json!({ "token": token }).to_string() + "\n";
    if let Err(err) = child.write(hello.as_bytes()) {
        let _ = child.kill();
        return Err(err.to_string());
    }
    Ok((events, child, token))
}

/// Where the API stores everything. `make dev` names a folder in the checkout, so
/// that development never touches the files of an installed Minke.
fn app_path(app: &AppHandle) -> Result<PathBuf, String> {
    if tauri::is_dev()
        && let Some(path) = std::env::var_os("MINKE_APP_PATH")
    {
        return Ok(path.into());
    }
    app.path().app_data_dir().map_err(|err| err.to_string())
}

/// Follows one process from its first line to its exit.
async fn supervise(app: AppHandle, mut events: Receiver<CommandEvent>, token: String) {
    let sidecar = app.state::<Sidecar>();
    let mut last_line = String::new();

    let started = timeout(START_TIMEOUT, wait_until_ready(&mut events, &mut last_line)).await;
    let reason = match started {
        Ok(Some(addr)) => {
            let origin = format!("http://{addr}");
            sidecar
                .state
                .send_replace(State::Ready(Connection { origin, token }));
            while let Some(event) = events.recv().await {
                note(event, &mut last_line);
            }
            describe_exit("The local API stopped", &last_line)
        }
        Ok(None) => describe_exit("The local API could not start", &last_line),
        Err(_) => "The local API took too long to start.".to_owned(),
    };

    // `stop` takes the child first, so finding it here means nobody asked.
    let unexpected = sidecar.child().take();
    let notify = unexpected.is_some();
    if let Some(child) = unexpected {
        // It has exited, except after a timeout.
        let _ = child.kill();
    }
    sidecar.state.send_replace(State::Stopped(reason.clone()));
    if notify {
        let _ = app.emit(STOPPED_EVENT, reason);
    }
}

/// The address from the ready line, or `None` when the process ended first.
async fn wait_until_ready(
    events: &mut Receiver<CommandEvent>,
    last_line: &mut String,
) -> Option<String> {
    while let Some(event) = events.recv().await {
        if let CommandEvent::Stdout(line) = &event
            && let Some(addr) = parse_ready(line)
        {
            return Some(addr);
        }
        note(event, last_line);
    }
    None
}

/// Passes the API's log on to the terminal, and remembers its last line.
fn note(event: CommandEvent, last_line: &mut String) {
    if let CommandEvent::Stderr(line) = event {
        let line = String::from_utf8_lossy(&line).trim().to_owned();
        if !line.is_empty() {
            if tauri::is_dev() {
                eprintln!("{line}");
            }
            *last_line = line;
        }
    }
}

fn describe_exit(what: &str, last_line: &str) -> String {
    // main.go ends a failure with this prefix. Other lines are ordinary log.
    match last_line.strip_prefix("minke-api: ") {
        Some(error) => format!("{what}: {error}"),
        None => format!("{what}."),
    }
}

fn parse_ready(line: &[u8]) -> Option<String> {
    #[derive(Deserialize)]
    struct Ready {
        event: String,
        addr: String,
    }
    let ready: Ready = serde_json::from_slice(line).ok()?;
    (ready.event == "ready").then_some(ready.addr)
}

fn new_token() -> Result<String, String> {
    let mut bytes = [0u8; 32];
    getrandom::fill(&mut bytes).map_err(|err| err.to_string())?;
    Ok(bytes.iter().map(|byte| format!("{byte:02x}")).collect())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn reads_the_ready_line_only() {
        let line = br#"{"event":"ready","addr":"127.0.0.1:5000","version":"0.1.0"}"#;
        assert_eq!(parse_ready(line).as_deref(), Some("127.0.0.1:5000"));
        assert_eq!(parse_ready(br#"{"event":"other","addr":"x"}"#), None);
        assert_eq!(parse_ready(b"listening"), None);
    }

    #[test]
    fn tokens_are_long_and_differ() {
        let (a, b) = (new_token().unwrap(), new_token().unwrap());
        assert_eq!(a.len(), 64);
        assert_ne!(a, b);
    }

    #[test]
    fn an_exit_quotes_an_error_but_not_the_log() {
        assert_eq!(
            describe_exit("Stopped", "minke-api: listen: in use"),
            "Stopped: listen: in use"
        );
        assert_eq!(
            describe_exit("Stopped", "level=INFO msg=stopped"),
            "Stopped."
        );
    }

    #[test]
    fn only_one_start_wins() {
        let sidecar = Sidecar::default();
        assert!(sidecar.claim());
        assert!(!sidecar.claim());
    }

    #[test]
    fn a_failure_reaches_the_waiting_window() {
        let sidecar = Sidecar::default();
        sidecar.state.send_replace(State::Stopped("no".into()));
        let result = tauri::async_runtime::block_on(sidecar.connection());
        assert_eq!(result, Err("no".to_owned()));
    }
}
