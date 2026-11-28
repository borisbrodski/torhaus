#![recursion_limit = "1024"]

// torhaus-crypto: the encryption end of the Torhaus Matrix hold.
//
// The agents never hold a key. This process owns one Matrix device per account,
// encrypts what the policy layer releases and decrypts what comes back, so the
// Go proxy (poc/matrix-hold) can keep reading plain text and deciding.
//
//   POST /send    {"account","room","type","content"} -> {"event_id"}
//   GET  /events  ?since=N&timeout=MS                 -> {"next":N,"events":[...]}
//   GET  /event   ?id=$eventId                        -> the decrypted event
//   GET  /health                                      -> {"ready":true,...}
//
// Only the reader account (the Torhaus account) feeds the event log; it is a
// member of both rooms, so senders share their room keys with its device.

use std::{collections::HashMap, error::Error, path::PathBuf, sync::Arc, time::Duration};

use matrix_sdk::{
    authentication::{matrix::MatrixSession, SessionTokens},
    config::SyncSettings,
    ruma::{OwnedRoomId, OwnedUserId, RoomId},
    store::RoomLoadSettings,
    Client, LoopCtrl, SessionMeta,
};
use serde::Deserialize;
use serde_json::{json, Value};
use tokio::{
    io::{AsyncReadExt, AsyncWriteExt},
    net::{TcpListener, UnixListener, UnixStream},
    sync::{Mutex, Notify},
};

type R<T> = Result<T, Box<dyn Error + Send + Sync>>;

#[derive(Deserialize, Clone)]
struct AccountCfg {
    user_id: String,
    token: String,
}

#[derive(Deserialize)]
struct Cfg {
    /// Unix socket of the homeserver.
    socket: String,
    /// Directory for the per-account crypto stores (sqlite). Keys survive a restart.
    store_dir: String,
    /// Unix socket this process listens on.
    api_socket: String,
    /// The account whose device reads the rooms, normally "torhaus".
    reader: String,
    accounts: HashMap<String, AccountCfg>,
}

struct App {
    clients: HashMap<String, Client>,
    log: Mutex<Vec<Value>>,
    notify: Notify,
    /// New on every start. The log lives in memory, so whoever reads it can see
    /// from this that its cursor belongs to an older run.
    generation: String,
}

fn log_line(event: &str, fields: &[(&str, String)]) {
    let mut m = serde_json::Map::new();
    m.insert("event".into(), json!(event));
    for (k, v) in fields {
        m.insert((*k).into(), json!(v));
    }
    println!("{}", Value::Object(m));
}

// ---- the homeserver listens on a Unix socket, reqwest speaks TCP ---------------
//
// A tiny forwarder bridges the two and adds X-Forwarded-For, which Synapse needs
// when it has no TCP listener at all (its login fails without it). The port is on
// the loopback interface only; localhost is not a security boundary, so the test
// installation accepts that and the real one will use a socket-aware client.

fn find(hay: &[u8], needle: &[u8]) -> Option<usize> {
    hay.windows(needle.len()).position(|w| w == needle)
}

async fn start_forwarder(unix_path: String) -> R<u16> {
    let listener = TcpListener::bind("127.0.0.1:0").await?;
    let port = listener.local_addr()?.port();
    tokio::spawn(async move {
        loop {
            let (mut tcp, _) = match listener.accept().await {
                Ok(v) => v,
                Err(_) => continue,
            };
            let path = unix_path.clone();
            tokio::spawn(async move {
                let mut buf: Vec<u8> = Vec::with_capacity(8192);
                let mut tmp = [0u8; 8192];
                let head_end = loop {
                    match tcp.read(&mut tmp).await {
                        Ok(0) => return,
                        Ok(n) => buf.extend_from_slice(&tmp[..n]),
                        Err(_) => return,
                    }
                    if let Some(i) = find(&buf, b"\r\n\r\n") {
                        break i + 4;
                    }
                    if buf.len() > 1 << 20 {
                        return;
                    }
                };
                let head = String::from_utf8_lossy(&buf[..head_end]).to_string();
                let mut out = String::with_capacity(head.len() + 64);
                for (i, line) in head.split("\r\n").enumerate() {
                    if line.is_empty() {
                        continue;
                    }
                    let low = line.to_ascii_lowercase();
                    if i > 0 && (low.starts_with("connection:") || low.starts_with("x-forwarded-for:")) {
                        continue;
                    }
                    out.push_str(line);
                    out.push_str("\r\n");
                    if i == 0 {
                        out.push_str("X-Forwarded-For: 127.0.0.1\r\n");
                        out.push_str("Connection: close\r\n");
                    }
                }
                out.push_str("\r\n");
                let mut ux = match UnixStream::connect(&path).await {
                    Ok(v) => v,
                    Err(_) => return,
                };
                if ux.write_all(out.as_bytes()).await.is_err() {
                    return;
                }
                if ux.write_all(&buf[head_end..]).await.is_err() {
                    return;
                }
                let _ = tokio::io::copy_bidirectional(&mut tcp, &mut ux).await;
            });
        }
    });
    Ok(port)
}

// ---- clients ------------------------------------------------------------------

async fn device_id_of(port: u16, token: &str) -> R<String> {
    let url = format!("http://127.0.0.1:{port}/_matrix/client/v3/account/whoami");
    let v: Value = matrix_sdk::reqwest::Client::new()
        .get(url)
        .bearer_auth(token)
        .send()
        .await?
        .text()
        .await
        .map(|t| serde_json::from_str(&t))??;
    match v.get("device_id").and_then(Value::as_str) {
        Some(d) => Ok(d.to_owned()),
        None => Err(format!("whoami gave no device_id: {v}").into()),
    }
}

async fn build_client(name: &str, cfg: &AccountCfg, port: u16, store_dir: &PathBuf) -> R<Client> {
    let device_id = device_id_of(port, &cfg.token).await?;
    let client = Client::builder()
        .homeserver_url(format!("http://127.0.0.1:{port}"))
        .sqlite_store(store_dir.join(name), None)
        .build()
        .await?;
    let user_id: OwnedUserId = cfg.user_id.parse()?;
    let session = MatrixSession {
        meta: SessionMeta { user_id, device_id: device_id.clone().into() },
        tokens: SessionTokens { access_token: cfg.token.clone(), refresh_token: None },
    };
    client.matrix_auth().restore_session(session, RoomLoadSettings::default()).await?;
    log_line("crypto_account_ready", &[("account", name.into()), ("device_id", device_id)]);
    Ok(client)
}

fn sync_settings() -> SyncSettings {
    SyncSettings::default().timeout(Duration::from_secs(30))
}

// ---- the event log ------------------------------------------------------------

const KEEP_TYPES: [&str; 3] = ["m.room.message", "m.reaction", "m.room.redaction"];

async fn reader_loop(app: Arc<App>, client: Client) {
    let app2 = app.clone();
    let res = client
        .sync_with_callback(sync_settings(), move |response| {
            let app = app2.clone();
            async move {
                let mut batch: Vec<Value> = Vec::new();
                for (room_id, room) in response.rooms.joined {
                    for ev in room.timeline.events {
                        let Ok(mut v) = serde_json::from_str::<Value>(ev.raw().json().get()) else {
                            continue;
                        };
                        let typ = v.get("type").and_then(Value::as_str).unwrap_or("").to_owned();
                        if typ == "m.room.encrypted" {
                            // Could not be decrypted. The policy layer must treat this
                            // as unreadable, never as harmless.
                            let id = v.get("event_id").and_then(Value::as_str).unwrap_or("").to_owned();
                            log_line("undecryptable_event", &[("event_id", id)]);
                            v["type"] = json!("torhaus.undecryptable");
                        } else if !KEEP_TYPES.contains(&typ.as_str()) {
                            continue;
                        }
                        v["room_id"] = json!(room_id.as_str());
                        batch.push(v);
                    }
                }
                if !batch.is_empty() {
                    let mut log = app.log.lock().await;
                    log.extend(batch);
                    drop(log);
                    app.notify.notify_waiters();
                }
                LoopCtrl::Continue
            }
        })
        .await;
    log_line("reader_loop_stopped", &[("error", format!("{res:?}"))]);
}

// ---- API ----------------------------------------------------------------------

async fn read_request(stream: &mut UnixStream) -> R<(String, String, Vec<u8>)> {
    let mut buf: Vec<u8> = Vec::with_capacity(4096);
    let mut tmp = [0u8; 4096];
    let head_end = loop {
        let n = stream.read(&mut tmp).await?;
        if n == 0 {
            return Err("closed".into());
        }
        buf.extend_from_slice(&tmp[..n]);
        if let Some(i) = find(&buf, b"\r\n\r\n") {
            break i + 4;
        }
        if buf.len() > 1 << 20 {
            return Err("head too long".into());
        }
    };
    let head = String::from_utf8_lossy(&buf[..head_end]).to_string();
    let mut lines = head.split("\r\n");
    let first = lines.next().unwrap_or("");
    let mut parts = first.split(' ');
    let method = parts.next().unwrap_or("").to_owned();
    let target = parts.next().unwrap_or("").to_owned();
    let mut want = 0usize;
    for line in lines {
        let low = line.to_ascii_lowercase();
        if let Some(rest) = low.strip_prefix("content-length:") {
            want = rest.trim().parse().unwrap_or(0);
        }
    }
    let mut body = buf[head_end..].to_vec();
    while body.len() < want {
        let n = stream.read(&mut tmp).await?;
        if n == 0 {
            break;
        }
        body.extend_from_slice(&tmp[..n]);
    }
    Ok((method, target, body))
}

async fn respond(stream: &mut UnixStream, status: u16, body: &Value) {
    let text = body.to_string();
    let head = format!(
        "HTTP/1.1 {status} X\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
        text.len()
    );
    let _ = stream.write_all(head.as_bytes()).await;
    let _ = stream.write_all(text.as_bytes()).await;
    let _ = stream.flush().await;
}

fn query(target: &str) -> HashMap<String, String> {
    let mut out = HashMap::new();
    if let Some((_, q)) = target.split_once('?') {
        for pair in q.split('&') {
            if let Some((k, v)) = pair.split_once('=') {
                out.insert(k.to_owned(), urldecode(v));
            }
        }
    }
    out
}

fn urldecode(s: &str) -> String {
    let b = s.as_bytes();
    let mut out = Vec::with_capacity(b.len());
    let mut i = 0;
    while i < b.len() {
        match b[i] {
            b'%' if i + 2 < b.len() => {
                let hex = std::str::from_utf8(&b[i + 1..i + 3]).unwrap_or("");
                match u8::from_str_radix(hex, 16) {
                    Ok(x) => {
                        out.push(x);
                        i += 3;
                    }
                    Err(_) => {
                        out.push(b[i]);
                        i += 1;
                    }
                }
            }
            b'+' => {
                out.push(b' ');
                i += 1;
            }
            c => {
                out.push(c);
                i += 1;
            }
        }
    }
    String::from_utf8_lossy(&out).to_string()
}

#[derive(Deserialize)]
struct SendReq {
    account: String,
    room: String,
    #[serde(rename = "type")]
    typ: String,
    content: Value,
}

async fn handle(app: Arc<App>, stream: &mut UnixStream) {
    let (method, target, body) = match read_request(stream).await {
        Ok(v) => v,
        Err(_) => return,
    };
    let path = target.split('?').next().unwrap_or("").to_owned();
    match (method.as_str(), path.as_str()) {
        ("GET", "/health") => {
            let accounts: Vec<&String> = app.clients.keys().collect();
            let n = app.log.lock().await.len();
            let gen = app.generation.clone();
            respond(stream, 200, &json!({"ready": true, "accounts": accounts, "events": n, "generation": gen}))
                .await;
        }
        ("GET", "/events") => {
            let q = query(&target);
            let since: usize = q.get("since").and_then(|s| s.parse().ok()).unwrap_or(0);
            let timeout: u64 = q.get("timeout").and_then(|s| s.parse().ok()).unwrap_or(0);
            let wait = Duration::from_millis(timeout.min(30_000));
            loop {
                let log = app.log.lock().await;
                if since > log.len() {
                    // A cursor past the end belongs to an earlier run of this
                    // process: answer at once so the caller sees the new
                    // generation and starts again instead of waiting.
                    let next = log.len();
                    drop(log);
                    let gen = app.generation.clone();
                    respond(stream, 200, &json!({"next": next, "events": [], "generation": gen})).await;
                    return;
                }
                if since < log.len() {
                    let events: Vec<Value> = log[since..].to_vec();
                    let next = log.len();
                    drop(log);
                    let gen = app.generation.clone();
                    respond(stream, 200, &json!({"next": next, "events": events, "generation": gen})).await;
                    return;
                }
                let next = log.len();
                drop(log);
                let gen = app.generation.clone();
                if wait.is_zero() {
                    respond(stream, 200, &json!({"next": next, "events": [], "generation": gen})).await;
                    return;
                }
                if tokio::time::timeout(wait, app.notify.notified()).await.is_err() {
                    let next = app.log.lock().await.len();
                    respond(stream, 200, &json!({"next": next, "events": [], "generation": gen})).await;
                    return;
                }
            }
        }
        ("GET", "/event") => {
            let q = query(&target);
            let id = q.get("id").cloned().unwrap_or_default();
            let log = app.log.lock().await;
            let found = log
                .iter()
                .find(|e| e.get("event_id").and_then(Value::as_str) == Some(id.as_str()))
                .cloned();
            drop(log);
            match found {
                Some(e) => respond(stream, 200, &e).await,
                None => respond(stream, 404, &json!({"error": "unknown event"})).await,
            }
        }
        ("POST", "/send") => {
            let req: SendReq = match serde_json::from_slice(&body) {
                Ok(v) => v,
                Err(e) => {
                    respond(stream, 400, &json!({"error": e.to_string()})).await;
                    return;
                }
            };
            match send_event(&app, &req).await {
                Ok(id) => respond(stream, 200, &json!({"event_id": id})).await,
                Err(e) => {
                    log_line("crypto_send_failed", &[("account", req.account.clone()), ("error", e.to_string())]);
                    respond(stream, 502, &json!({"error": e.to_string()})).await;
                }
            }
        }
        _ => respond(stream, 404, &json!({"error": "no such call"})).await,
    }
}

async fn send_event(app: &App, req: &SendReq) -> R<String> {
    let client = app.clients.get(&req.account).ok_or("unknown account")?;
    let room_id: OwnedRoomId = RoomId::parse(&req.room)?;
    let room = client.get_room(&room_id).ok_or("account is not in this room")?;
    let resp = room.send_raw(&req.typ, req.content.clone()).await?;
    Ok(resp.response.event_id.to_string())
}

// ---- main ---------------------------------------------------------------------

#[tokio::main]
async fn main() -> R<()> {
    let mut args = std::env::args().skip(1);
    let mut cfg_path = String::new();
    while let Some(a) = args.next() {
        match a.as_str() {
            "-config" | "--config" => cfg_path = args.next().unwrap_or_default(),
            other => return Err(format!("unknown argument {other}").into()),
        }
    }
    if cfg_path.is_empty() {
        return Err("-config <file> is required".into());
    }
    let cfg: Cfg = serde_json::from_slice(&std::fs::read(&cfg_path)?)?;
    let store_dir = PathBuf::from(&cfg.store_dir);
    std::fs::create_dir_all(&store_dir)?;

    let port = start_forwarder(cfg.socket.clone()).await?;
    log_line("forwarder_ready", &[("port", port.to_string())]);

    let mut clients = HashMap::new();
    for (name, acc) in &cfg.accounts {
        let client = build_client(name, acc, port, &store_dir).await?;
        // One sync before serving: it uploads this device's keys and makes the
        // rooms known, which sending needs.
        client.sync_once(SyncSettings::default().timeout(Duration::from_secs(5))).await?;
        // Sign this device with the account's own cross-signing identity,
        // creating that identity on first start. Without it every client shows
        // "encrypted by a device not verified by its owner", which is a fair
        // complaint: an unsigned device is one the account never vouched for.
        match client.encryption().bootstrap_cross_signing_if_needed(None).await {
            Ok(()) => {
                let status = client.encryption().cross_signing_status().await;
                log_line(
                    "cross_signing_ready",
                    &[("account", name.clone()), ("status", format!("{status:?}"))],
                );
            }
            Err(e) => log_line(
                "cross_signing_failed",
                &[("account", name.clone()), ("error", e.to_string())],
            ),
        }
        clients.insert(name.clone(), client);
    }
    let reader = clients.get(&cfg.reader).ok_or("reader account not in accounts")?.clone();

    let generation = format!(
        "{:x}",
        std::time::SystemTime::now().duration_since(std::time::UNIX_EPOCH)?.as_nanos()
    );
    let app = Arc::new(App {
        clients,
        log: Mutex::new(Vec::new()),
        notify: Notify::new(),
        generation: generation.clone(),
    });

    for (name, client) in &app.clients {
        if *name == cfg.reader {
            continue;
        }
        let c = client.clone();
        let n = name.clone();
        tokio::spawn(async move {
            let res = c.sync(sync_settings()).await;
            log_line("sync_loop_stopped", &[("account", n), ("error", format!("{res:?}"))]);
        });
    }
    tokio::spawn(reader_loop(app.clone(), reader));

    let api = PathBuf::from(&cfg.api_socket);
    let _ = std::fs::remove_file(&api);
    let listener = UnixListener::bind(&api)?;
    // Only this user may talk to it.
    std::fs::set_permissions(&api, <std::fs::Permissions as std::os::unix::fs::PermissionsExt>::from_mode(0o600))?;
    log_line(
        "crypto_started",
        &[("socket", cfg.api_socket.clone()), ("reader", cfg.reader.clone()), ("generation", generation)],
    );
    loop {
        let (mut stream, _) = listener.accept().await?;
        let app = app.clone();
        tokio::spawn(async move {
            handle(app, &mut stream).await;
        });
    }
}
