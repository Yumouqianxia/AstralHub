#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

use std::{
    fs::{self, OpenOptions},
    io::{Read, Write},
    net::{SocketAddr, TcpStream},
    os::windows::process::CommandExt,
    path::PathBuf,
    process::{Child, Command, Stdio},
    sync::Mutex,
    thread,
    time::{Duration, Instant},
};
use tauri::{
    menu::MenuBuilder,
    tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent},
    AppHandle, Manager, RunEvent, WebviewUrl, WebviewWindowBuilder, WindowEvent,
};
use uuid::Uuid;

#[derive(Default)]
struct ConsoleProcess(Mutex<Option<Child>>);

impl ConsoleProcess {
    fn stop(&self) {
        let Ok(mut process) = self.0.lock() else { return };
        let Some(mut child) = process.take() else { return };
        drop(child.stdin.take());
        let deadline = Instant::now() + Duration::from_secs(12);
        while Instant::now() < deadline {
            if matches!(child.try_wait(), Ok(Some(_))) {
                return;
            }
            thread::sleep(Duration::from_millis(60));
        }
        let _ = child.kill();
        let _ = child.wait();
    }
}

fn show_window(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.unminimize();
        let _ = window.show();
        let _ = window.set_focus();
    }
}

fn startup_error(app: &AppHandle, message: &str) {
    if let Some(window) = app.get_webview_window("main") {
        let message = serde_json::to_string(message).unwrap_or_default();
        let _ = window.eval(format!("document.querySelector('p').textContent = {message}"));
    }
}

fn matches_console(address: SocketAddr, instance: &str) -> bool {
    let timeout = Duration::from_millis(350);
    let Ok(mut stream) = TcpStream::connect_timeout(&address, timeout) else {
        return false;
    };
    let _ = stream.set_read_timeout(Some(timeout));
    let _ = stream.set_write_timeout(Some(timeout));
    if write!(stream, "GET /health HTTP/1.1\r\nHost: {address}\r\nConnection: close\r\n\r\n").is_err() {
        return false;
    }
    let mut response = String::new();
    if stream.take(4096).read_to_string(&mut response).is_err() || !response.starts_with("HTTP/1.1 200 ") {
        return false;
    }
    response.lines().take_while(|line| !line.is_empty()).any(|line| {
        line.split_once(':').is_some_and(|(key, value)| {
            key.eq_ignore_ascii_case("X-AstralHub-Instance") && value.trim() == instance
        })
    })
}

fn start_console(app: &AppHandle) -> Result<SocketAddr, String> {
    let port = match std::env::var("ASTRALHUB_PORT") {
        Ok(value) => value
            .parse::<u16>()
            .ok()
            .filter(|port| *port >= 1024)
            .ok_or("ASTRALHUB_PORT 需要是 1024 至 65535 的端口")?,
        Err(_) => 18768,
    };
    let address = SocketAddr::from(([127, 0, 0, 1], port));
    let instance = Uuid::new_v4().to_string();
    let data_dir = match std::env::var_os("ASTRALHUB_DATA_DIR") {
        Some(path) => PathBuf::from(path),
        None => app.path().app_data_dir().map_err(|err| err.to_string())?,
    };
    let data_dir = std::path::absolute(data_dir).map_err(|err| err.to_string())?;
    fs::create_dir_all(&data_dir).map_err(|err| err.to_string())?;
    let log_path = data_dir.join("console.log");
    let log = OpenOptions::new()
        .create(true)
        .append(true)
        .open(&log_path)
        .map_err(|err| err.to_string())?;
    let executable = std::env::current_exe()
        .map_err(|err| err.to_string())?
        .with_file_name("astralhub-console.exe");
    let state = app.state::<ConsoleProcess>();
    let mut process = state.0.lock().map_err(|err| err.to_string())?;
    *process = Some(
        Command::new(executable)
            .args(["-port", &port.to_string(), "-parent-stdin"])
            .arg("-data-dir")
            .arg(&data_dir)
            .env("ASTRALHUB_INSTANCE", &instance)
            .env("ASTRALHUB_PARENT_PID", std::process::id().to_string())
            .stdin(Stdio::piped())
            .stdout(Stdio::null())
            .stderr(Stdio::from(log))
            .creation_flags(0x08000000) // CREATE_NO_WINDOW
            .spawn()
            .map_err(|err| format!("无法启动星枢控台服务 · {err}"))?,
    );
    drop(process);

    let deadline = Instant::now() + Duration::from_secs(20);
    while Instant::now() < deadline {
        if matches_console(address, &instance) {
            return Ok(address);
        }
        let mut process = state.0.lock().map_err(|err| err.to_string())?;
        let child = process.as_mut().ok_or("星枢正在退出")?;
        if let Some(status) = child.try_wait().map_err(|err| err.to_string())? {
            *process = None;
            return Err(format!("控台服务启动失败（{status}）。请查看 {}", log_path.display()));
        }
        drop(process);
        thread::sleep(Duration::from_millis(120));
    }
    state.stop();
    Err(format!("控台服务等待超时。请查看 {}", log_path.display()))
}

fn main() {
    let app = tauri::Builder::default()
        .plugin(tauri_plugin_single_instance::init(|app, _, _| show_window(app)))
        .manage(ConsoleProcess::default())
        .setup(|app| {
            let console_port = std::env::var("ASTRALHUB_PORT").map_or(Some(18768), |port| port.parse::<u16>().ok());
            let window = WebviewWindowBuilder::new(app, "main", WebviewUrl::App("index.html".into()))
                .title("星枢 AstralHub")
                .inner_size(1220.0, 820.0)
                .min_inner_size(880.0, 620.0)
                .decorations(false)
                .disable_drag_drop_handler()
                .on_navigation(move |url| match (url.scheme(), url.host_str()) {
                    ("http", Some("127.0.0.1")) => url.port() == console_port,
                    ("http", Some("tauri.localhost")) | ("tauri", Some("localhost")) => url.port().is_none(),
                    _ => false,
                })
                .build()?;
            let menu = MenuBuilder::new(app)
                .text("open", "打开星枢窗口")
                .separator()
                .text("exit", "退出星枢")
                .build()?;
            TrayIconBuilder::new()
                .icon(app.default_window_icon().expect("bundled app icon").clone())
                .tooltip("星枢 AstralHub")
                .show_menu_on_left_click(false)
                .menu(&menu)
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "open" => show_window(app),
                    "exit" => app.exit(0),
                    _ => {}
                })
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                        show_window(tray.app_handle());
                    }
                })
                .build(app)?;
            let app = app.handle().clone();
            thread::spawn(move || match start_console(&app) {
                Ok(address) => {
                    if let Err(err) = window.navigate(format!("http://{address}/").parse().unwrap()) {
                        startup_error(&app, &format!("无法打开控台页面 · {err}"));
                    }
                    // Watch sidecar exit: exit code 42 means updater handed off to NSIS installer
                    // and requests a clean automatic desktop shutdown so files are unlocked.
                    let watch_app = app.clone();
                    thread::spawn(move || loop {
                        thread::sleep(Duration::from_millis(250));
                        let exited_for_update = {
                            let state = watch_app.state::<ConsoleProcess>();
                            let Ok(mut guard) = state.0.lock() else { break };
                            if guard.is_none() {
                                break;
                            }
                            let exited = guard.as_mut().and_then(|c| c.try_wait().ok().flatten());
                            if let Some(status) = exited {
                                *guard = None;
                                status.code() == Some(42)
                            } else {
                                false
                            }
                        };
                        if exited_for_update {
                            watch_app.exit(0);
                            break;
                        }
                    });
                }
                Err(err) => startup_error(&app, &err),
            });
            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .build(tauri::generate_context!())
        .expect("failed to initialize AstralHub");
    app.run(|app, event| {
        if let RunEvent::Exit = event {
            app.state::<ConsoleProcess>().stop();
        }
    });
}
