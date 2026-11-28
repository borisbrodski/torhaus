# matrix-hold: holding agent messages on the reading side

Proof of concept for step 1 of the vault task "03 - PoC Matrix agent".

Two scripted bots talk in an unencrypted Matrix room. They reach the homeserver
only through a small proxy. The proxy flags a message, the conversation stops,
a human is asked in the room and decides with a reaction: ✅ delivers, ❌ deletes.

## Two rooms
- "Torhaus demo": the agents talk here. A held message gets ⚠️ and a short note.
- "Torhaus approvals": only the approver and the Torhaus account. One request per
  held message, with its text, the reason and a link to it. A reaction with ✅ or ❌
  on the request, on the note or on the message itself decides.

## Parts
- `proxy.go`: the proxy. Agent socket with an allowlist of four calls (versions,
  whoami, filtered sync, send text); human socket that passes everything through
  but refuses agent credentials; the approval loop that reads reactions.
- `bot.go`: the two bots and their script. Agent a's second line trips the rule.
- `setup.go`: creates the accounts (torhaus, human, agent-a, agent-b) and the room.
- `deploy/`: install, uninstall and self-test, all over SSH as a test user.

Go standard library only. Synapse runs as a rootless Podman container with
`--network=none` and listens on a Unix socket; nothing listens on a TCP port.

## Use
    deploy/deploy.sh install torhaus-t1      # build, install, start
    ssh torhaus-t1@localhost python3 - < deploy/selftest-remote.py
    deploy/deploy.sh uninstall torhaus-t1

Everything lives in `~/torhaus-demo` of the test user:
`run/agents.sock`, `run/human.sock`, `state/` (tokens, hold state),
`secrets/human-password.txt`. Audit log: `journalctl --user -u torhaus-demo-proxy`.

## Reaching it with Element
Test installations hold no real data, so the proxy may open ports for humans.
`~/torhaus-demo/proxy.env` of the test user sets them:

    PROXY_FLAGS=-human-tcp 0.0.0.0:18008 -human-tls 0.0.0.0:18448

`-human-tcp` is plain HTTP, `-human-tls` is HTTPS with a self-signed test
certificate (created in `~/torhaus-demo/tls`). Both are IPv4 only, on purpose:
the local network can reach them, the internet cannot. Sign in with the address
and login from the vault page "Test accounts", then write `!start` in the room
"Torhaus demo".

Without the flags only the Unix socket `run/human.sock` exists; forward it with
`ssh -N -L 8008:/home/torhaus-t1/torhaus-demo/run/human.sock torhaus-t1@<host>`.

## Known limits
- Demo rules are two regular expressions (`demoRules` in `proxy.go`).
- The sending agent is not told that its message is held.
- Messages sent after a held one are delivered; an approved message arrives late.
- An approved message reaches the other agent with its next sync, within 10 s.
- Tokens come from plain registration, not yet from the Matrix Authentication Service.
