# matrix-e2ee — the hold in end-to-end encrypted rooms

Step 2 of [[Tasks/03 - PoC Matrix agent]]. Step 1 (`../matrix-hold`) holds flagged
messages in plain rooms. The question this part answers: **does the hold still
work when the room is encrypted?** It does, and the arrangement is better than a
normal Matrix client, because the sandbox never holds a key.

## The idea

A filter that cannot read is not a filter. In an encrypted room the body is a
megolm ciphertext, so somebody has to decrypt — and it must not be the agent.

    agent (no keys)  ──plain Matrix──►  Go proxy (rules, hold, state)
                                              │  plain text
                                              ▼
                                        torhaus-crypto (Rust, matrix-sdk)
                                              │  m.room.encrypted
                                              ▼
                                           Synapse

* The **agent speaks plain Matrix** to the proxy over a Unix socket and holds no
  device, no olm session, no room key. It cannot even ask for one: the proxy's
  allowlist refuses `/keys/*`, `/sendToDevice/*`, `/room_keys/*` and sending
  `m.room.encrypted`.
* The **Go proxy keeps the whole policy**: rules, the hold, the approvals room,
  the reactions, the state file. It still works on plain text, so nothing from
  step 1 had to be rewritten for encryption.
* **torhaus-crypto** (this directory) owns one Matrix device per account and does
  nothing else: encrypt what the proxy releases, decrypt what comes back.
  Audited crypto (vodozemac through matrix-sdk) rather than a hand-written olm.

Writing crypto by hand was the alternative and was rejected. Rust is used here
exactly where it earns its place ([[Gateway]]).

## Parts

| File | What it does |
|---|---|
| `src/main.rs` | the crypto process: three clients, the decrypted log, four calls |
| `setup-e2ee.py` | creates the two **encrypted** rooms beside the step-1 ones and writes the state |
| `deploy/install-e2ee-remote.sh` | installs it as systemd user services next to the step-1 demo |
| `deploy/selftest-e2ee.py` | the end-to-end test, including the fences and the ciphertext check |

The proxy side lives in `../matrix-hold/crypto.go` (client plus the encrypted
sync path) and is switched on with `torhaus-demo proxy -crypto <socket>`.

## The four calls of the crypto process

    POST /send    {"account","room","type","content"} -> {"event_id"}
    GET  /events  ?since=N&timeout=MS                 -> {"next","generation","events":[...]}
    GET  /event   ?id=$eventId                        -> the decrypted event
    GET  /health                                      -> {"ready","accounts","generation"}

`/events` is the reading side of the hold: everything an agent may see comes from
there, filtered by the proxy. Reactions and redactions stay unencrypted in Matrix
(Element sends them that way), so the ✅/❌ path needs no crypto at all.

## Build and install

    cargo build --release                   # needs the Rust toolchain
    scp target/release/torhaus-e2ee  <test user>:torhaus-e2ee.bin
    scp ../matrix-hold/torhaus-demo  <test user>:torhaus-demo.bin
    scp setup-e2ee.py deploy/install-e2ee-remote.sh <test user>:
    ssh <test user> bash install-e2ee-remote.sh

`matrix-sdk` is pinned to the release before the newest one, because the newest
was days old and our dependency rule keeps fresh releases out ([[Gateway]]).

## What the test proves

* both rooms really have `m.room.encryption` (megolm)
* the server stores ciphertext, and the secret string appears nowhere in plain
  text on it
* an agent cannot upload, query or claim keys, cannot send to-device messages,
  cannot reach key backup, cannot send an encrypted event
* the flagged message is held: the other agent's own sync does not contain it,
  and the conversation stops
* a request with a link arrives in the approvals room
* ✅ delivers it and the conversation runs on; ❌ redacts it and it never arrives
* the agents get plain messages only — never an encrypted event, never a key
* keys survive a restart of the crypto process: the devices stay the same and
  the room still decrypts

## Known limits

* The decrypted log lives in memory. A restart of the crypto process starts it
  again; the `generation` field tells the proxy to begin from the start, and
  events are skipped by id so nothing arrives twice. History before the restart
  is not re-read.
* An approved message is handed to each other agent **once**. With two sessions
  of the same agent account, only one of them gets it.
* The crypto process reaches Synapse through a loopback TCP forwarder, because
  reqwest cannot speak Unix sockets. Localhost is not a security boundary; a
  real installation needs a socket-aware client here.
* Device identities are created on first start (`bootstrap_cross_signing`), so
  every device is signed by its own account. Without that, clients warn
  "encrypted by a device not verified by its owner". Synapse accepts the first
  upload without interactive auth; replacing the keys later would need it.
  What is still missing is the *other* direction: a human verifying the agent
  accounts' identities once.
* `!start` from the test is sent unencrypted (the test has no crypto client);
  Element marks such a message. Everything the agents and Torhaus send is
  encrypted.

## torhaus-recovery

Element lets nobody into an encrypted account until the session is verified, and
verification needs another verified device or a recovery key. An installation
that never made one locks its human out the first time they log in somewhere
new.

```sh
cargo build --release --bin recovery
./target/release/recovery -homeserver http://127.0.0.1:18000 -user boris -password PW --show
```

`--show` is for an account that has no cross-signing identity yet: it creates
secret storage and a key backup, prints the recovery key once, then logs out and
removes the device it used. Nothing is lost, which is why this belongs in
`torhaus install`, before the human's first login.

`--reset` is for an account that already has an identity whose private keys live
on a device nobody can reach any more. It replaces the identity and **deletes
the old key backup**: messages encrypted before the reset stay readable only on
devices that still hold their keys. Without `--reset` the tool refuses such an
account rather than guessing — the destructive step is never the default.
