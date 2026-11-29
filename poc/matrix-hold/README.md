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
  whoami, filtered sync, send text); a human side that passes everything through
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
`run/agents.sock`, `state/` (tokens, hold state),
`secrets/human-password.txt`. Audit log: `journalctl --user -u torhaus-demo-proxy`.

## Reaching it with Element
The human side is one TLS listener on loopback that demands a client
certificate from the installation's CA, and the door in front of it:

    https://<host>:18443          the door, TLS, nothing asked of your client
    127.0.0.1:18448               the listener behind it, certificate required

Sign in with the address and login from the vault page "Test accounts", trust
the installation's `ca.crt` once on the device, then write `!start` in the room
"Torhaus demo".

There is no Unix socket and no plaintext port on the human side. Both were a
way around the certificate for anything running as this Linux user, agent
processes included — see [../../install/MATRIX.md](../../install/MATRIX.md).

## Installing it
`torhaus matrix install` builds this whole channel from scratch, with the
hardening the scripts in `deploy/` never had. `deploy/deploy.sh` remains for
building and pushing the binary alone while working on it.
