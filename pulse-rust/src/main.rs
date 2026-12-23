//! Pulse answers "when did I last do that?". This is the Rust port, kept to compare with the Blood
//! version. The environment variables are the same.

mod app;
mod calendar;
mod days;
mod rhythm;
mod store;
mod trace;
mod views;

use std::{env, net::Ipv4Addr, process::ExitCode};

use jiff::tz::TimeZone;
use tokio::{
    net::TcpListener,
    signal::unix::{SignalKind, signal},
};

fn var(name: &str, fallback: &str) -> String {
    env::var(name).ok().filter(|v| !v.is_empty()).unwrap_or_else(|| fallback.into())
}

async fn run() -> Result<(), String> {
    let (host, port) = (var("PULSE_HOST", "127.0.0.1"), var("PULSE_PORT", "4747"));
    let (password, path, zone) = (var("PULSE_PASSWORD", ""), var("PULSE_DB", "pulse.db"), var("TZ", "UTC"));

    let ip: Ipv4Addr = host.parse().map_err(|_| format!("PULSE_HOST={host} isn't an IPv4 address."))?;
    let number = port.parse::<u16>().ok().filter(|&n| n > 0).ok_or(format!("PULSE_PORT={port} isn't a port."))?;
    if !password.is_empty() && password.len() < 8 {
        return Err("PULSE_PASSWORD needs at least 8 characters.".into());
    }
    if password.is_empty() && !ip.is_loopback() && var("PULSE_OPEN", "") != "1" {
        return Err(format!(
            "Listening on {host} lets other machines in. Set PULSE_PASSWORD, or PULSE_OPEN=1 if something else guards it."
        ));
    }
    let zone =
        TimeZone::get(&zone).map_err(|_| format!("TZ={zone} isn't a time zone this machine knows. Use a name such as Europe/Paris."))?;
    let store = store::Store::open(&path).map_err(|e| format!("couldn't open the database: {e}"))?;

    let cant_listen = |e| format!("couldn't listen on {host}:{port}: {e}");
    let mut terminate = signal(SignalKind::terminate()).map_err(cant_listen)?;
    let mut interrupt = signal(SignalKind::interrupt()).map_err(cant_listen)?;
    let listener = TcpListener::bind((ip, number)).await.map_err(cant_listen)?;
    eprintln!("Pulse is at http://{host}:{port}, keeping its data in {path}");
    let router = app::router(app::App { store, zone, password, throttle: (0, 0) });
    axum::serve(listener, router)
        .with_graceful_shutdown(async move {
            tokio::select! {
                _ = terminate.recv() => {}
                _ = interrupt.recv() => {}
            }
        })
        .await
        .map_err(|e| e.to_string())
}

#[tokio::main(flavor = "current_thread")]
async fn main() -> ExitCode {
    match run().await {
        Ok(()) => ExitCode::SUCCESS,
        Err(e) => {
            eprintln!("pulse: {e}");
            ExitCode::FAILURE
        }
    }
}
