// torhaus-readcheck — log in the way the human does and report what can be read.
//
// The question this answers is the only one that matters to a person looking at
// Element: when an agent writes in an encrypted room, can the human's own
// device decrypt it? Everything else about the encrypted path can be right
// while this is wrong — a device that did not exist when a message was sent
// never receives that message's key, and Element then shows the grey
// "Unable to decrypt message" for ever.
//
// So this logs in with the account's password, syncs like any client, and
// counts what came back: decrypted, undecryptable, plain.
//
//	torhaus-readcheck -socket ~/torhaus-demo/synapse/run/main.sock \
//	    -user boris -password PW -room '!abc:server' [-wait 60] [-expect TEXT]
//
// With -wait it keeps syncing until something decryptable arrives (or the time
// runs out), which is what a test wants: send, then watch the human's side.
use matrix_sdk::{
    config::SyncSettings,
    deserialized_responses::TimelineEventKind,
    ruma::{events::AnySyncTimelineEvent, RoomId},
    Client,
};
use serde_json::json;
use std::{process::exit, time::{Duration, Instant}};
use torhaus_e2ee::{start_forwarder, R};

fn arg(args: &[String], name: &str) -> Option<String> {
    args.iter().position(|a| a == name).and_then(|i| args.get(i + 1)).cloned()
}

#[tokio::main]
async fn main() {
    if let Err(e) = run().await {
        eprintln!("torhaus-readcheck: {e}");
        exit(1);
    }
}

struct Counts {
    decrypted: usize,
    undecryptable: usize,
    plain: usize,
    bodies: Vec<String>,
}

async fn run() -> R<()> {
    let args: Vec<String> = std::env::args().collect();
    // The room may be named outright or taken from the installation's own state
    // file, which is what a caller in a shell script should do: one quoting
    // mistake there and a test watches a room nobody writes to.
    let room = match (arg(&args, "-room"), arg(&args, "-state")) {
        (Some(r), _) => Some(r),
        (None, Some(path)) => {
            let v: serde_json::Value = serde_json::from_slice(&std::fs::read(&path)?)?;
            let key = if args.iter().any(|a| a == "--approvals") { "approvals_room_id" } else { "room_id" };
            v.get(key).and_then(|r| r.as_str()).map(str::to_owned)
        }
        _ => None,
    };
    let (user, pass, room) = match (arg(&args, "-user"), arg(&args, "-password"), room) {
        (Some(u), Some(p), Some(r)) if !r.is_empty() => (u, p, r),
        _ => {
            eprintln!("usage: torhaus-readcheck (-homeserver URL | -socket PATH) -user U -password PW\n\
                       \t(-room ID | -state .../state/setup.json [--approvals]) [-wait SECONDS] [-expect TEXT]");
            exit(2);
        }
    };
    let home = match (arg(&args, "-homeserver"), arg(&args, "-socket")) {
        (Some(h), None) => h,
        (None, Some(path)) => format!("http://127.0.0.1:{}", start_forwarder(path).await?),
        _ => {
            eprintln!("one of -homeserver or -socket");
            exit(2);
        }
    };
    let wait: u64 = arg(&args, "-wait").and_then(|s| s.parse().ok()).unwrap_or(0);
    let expect = arg(&args, "-expect");
    // A store of its own per run: two of these sharing one sqlite store is a
    // confusing way to find out that a client saw nothing.
    let store = arg(&args, "-store").unwrap_or_else(|| {
        std::env::temp_dir()
            .join(format!("torhaus-readcheck-{}", std::process::id()))
            .to_string_lossy()
            .into_owned()
    });
    let _ = std::fs::remove_dir_all(&store);

    let client = Client::builder().homeserver_url(&home).sqlite_store(&store, None).build().await?;
    client
        .matrix_auth()
        .login_username(&user, &pass)
        .initial_device_display_name("torhaus readcheck")
        .await?;
    let room_id = RoomId::parse(&room)?;

    // A first sync, so this device is on the server and known to the senders.
    client.sync_once(SyncSettings::default()).await?;

    let deadline = Instant::now() + Duration::from_secs(wait);
    let mut counts = Counts { decrypted: 0, undecryptable: 0, plain: 0, bodies: vec![] };
    // What arrives from here on is exactly what a person's client receives
    // after signing in, which is the thing being measured. (Reading history
    // backwards would measure something else: whether keys for messages sent
    // before this device existed can be fetched, and they cannot.)
    let mut syncs = 0u32;
    loop {
        let response = client.sync_once(SyncSettings::default().timeout(Duration::from_secs(5))).await?;
        syncs += 1;
        // Progress on stderr, so a run that sees nothing can say whether it was
        // syncing at all, and whether this room was ever in a response.
        eprintln!(
            "sync {syncs}: delta {} room(s), {} event(s) here; store has {} joined room(s), this one {}",
            response.rooms.joined.len(),
            response.rooms.joined.get(&room_id).map(|u| u.timeline.events.len()).unwrap_or(0),
            client.joined_rooms().len(),
            if client.get_room(&room_id).is_some() { "known" } else { "MISSING" }
        );
        if let Some(update) = response.rooms.joined.get(&room_id) {
            for ev in &update.timeline.events {
                match &ev.kind {
                    TimelineEventKind::Decrypted(_) => counts.decrypted += 1,
                    TimelineEventKind::UnableToDecrypt { .. } => counts.undecryptable += 1,
                    TimelineEventKind::PlainText { .. } => counts.plain += 1,
                }
                if let Ok(AnySyncTimelineEvent::MessageLike(m)) = ev.raw().deserialize() {
                    if let Some(content) = m.original_content() {
                        let v = serde_json::to_value(&content).unwrap_or_default();
                        if let Some(body) = v.get("body").and_then(|b| b.as_str()) {
                            counts.bodies.push(body.to_string());
                        }
                    }
                }
            }
        }
        let found = expect
            .as_ref()
            .map(|t| counts.bodies.iter().any(|b| b.contains(t)))
            .unwrap_or(counts.decrypted > 0);
        if found || Instant::now() >= deadline {
            println!(
                "{}",
                json!({
                    "decrypted": counts.decrypted,
                    "undecryptable": counts.undecryptable,
                    "plain": counts.plain,
                    "found_expected": found,
                    "last": counts.bodies.iter().rev().take(4).cloned().collect::<Vec<_>>(),
                })
            );
            // A grey box in Element is an undecryptable event, so one of those
            // fails this check just as a missing message does.
            if !found || counts.undecryptable > 0 {
                exit(1);
            }
            return Ok(());
        }
    }
}
