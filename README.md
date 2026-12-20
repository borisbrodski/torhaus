<p align="center">
  <img src="website/assets/img/og.png" alt="Torhaus" width="720">
</p>

<h1 align="center">Torhaus</h1>

<p align="center">
  A house for agents you cannot trust.<br>
  <a href="https://torhaus.openbrod.org">torhaus.openbrod.org</a>
</p>

---

Torhaus runs AI agent harnesses — Hermes first, others later — inside Firecracker
microVMs behind a gateway that is the only way out. It is built on one assumption:

> **The model is the attacker.** Trojaned, prompt-injected, or simply careless.
> The walls must hold either way.

**Status: prototype.** The human-in-the-loop channel runs end to end and is
tested, and a real harness works behind it: Hermes, in a sandbox with no
network, reaching one pinned model through a gateway that logs every call, and
answering a human in a Matrix room. The microVM boots and runs the same harness
from the same image, but has no way out yet — that needs the root helper for the
tap device. Nothing here is ready for production, and the design still changes.

## The three rules everything else follows

1. **The model is the attacker.** A sleeper that behaves until it is trusted, an
   injection carried in a README, a model that reward-hacks around a test — all
   the same adversary.
2. **Only deterministic code enforces.** Briefings, constitutions and monitors
   shape behaviour and catch mistakes; they never carry a boundary. Every
   boundary that matters is code outside the model.
3. **Never sensitive data *and* a way out in the same place.** Secrets are
   brokered per request, never handed to the sandbox. Anything that leaves
   passes a checkpoint that can read it.

## What is in here

| Path | What it is |
|---|---|
| `cmd/` | The services: `torhaus-edge`, the one door from outside; `torhaus-gateway`, the only way an agent reaches a model; `torhaus-harness`, the agent at work inside its sandbox; `torhaus-admin`, the view an installation has of itself. |
| `install/` | `torhaus`, the installer and updater: a small root part for Firecracker, the guest kernel and KVM access, and a rootless part for everything else. Every download pinned and hash-checked. |
| `images/agent/` | The agent VM's filesystem: Debian, a pinned Hermes in its own venv, one init script, no ssh and no credentials. |
| `tests/` | `tests/run` — wipes a throw-away user, installs from nothing, and checks that an agent can actually work in the result. |
| `poc/matrix-hold/` | The human-in-the-loop channel: a Matrix proxy in Go (standard library only) that holds flagged agent messages until a human reacts ✅ or ❌. |
| `poc/matrix-e2ee/` | The same hold in end-to-end encrypted rooms. A small Rust process owns the Matrix devices and the keys; the agents hold none. |
| `tools/` | Helpers for the test machine. |
| `website/` | The site at torhaus.openbrod.org — plain HTML, no build step. |

Each prototype has its own README and its own end-to-end test.
[install/MATRIX.md](install/MATRIX.md) describes the channel,
[install/HARNESS.md](install/HARNESS.md) the harness and its gateway.

## What runs today

Two agents talk in a Matrix room. A rule flags a message, the gateway holds it,
and a human decides:

```
agent-a  Step 3: the configuration is in place. For the database use password = hunter2-demo
torhaus  ⚠️ Held, not delivered to other agents: looks like a credential (rule secret-pattern)
         — agent-b stays silent; the conversation stops here —
you      ✅
torhaus  ✅ Delivered to the other agents. Approved by you.
agent-b  Thanks, noted. Step 4: the migration ran.
```

Tested, in both the plain and the encrypted variant:

- the flagged message never reaches the other agent before a human decides;
- agents may call a filtered sync and nothing else — no history, no single
  event, no reactions;
- with encryption on, the agent has no device, no olm session and no room key,
  and is refused at `/keys/upload`, `/keys/query`, `/keys/claim`,
  `/sendToDevice` and key backup;
- the homeserver stores ciphertext; the flagged secret appears nowhere in clear;
- a rejected message is redacted, and the sender is told one fixed sentence, not the reason;
- the approving reaction is only accepted from an allowlisted human;
- agent devices are cross-signed, and keys survive a restart.

And a harness works in a room of its own. The human writes a task; the agent
answers from a container with no network at all:

```
you          Write the single word torhaus into hello.txt in your workspace, then answer: done
agent-hermes …still working (1m30s).
agent-hermes Wrote /workspace/hello.txt containing "torhaus".
             done
```

While it works, the model it uses is not its choice. The gateway rewrites every
request to the one model the installation serves, and the audit line says what
happened:

```
{"event":"model_call","model_asked_for":"gpt-4o-mini","model_used":"general",
 "prompt_tokens":"11135","completion_tokens":"157","ms":"20753"}
```

Tested from inside the sandbox: no interface but loopback, no DNS, the model's
real address unreachable, the gateway's other calls refused, the harness's
Matrix surface still two calls — and a message of its own that looks like a
credential held for the human, like anyone else's.

## Installing

```sh
./install/torhaus root-steps      # the three root commands, if any are missing
./install/torhaus install         # directories, config, firecracker, guest kernel
./install/torhaus image build     # the agent VM image
./install/torhaus vm run --mode selftest

./install/torhaus matrix install   # homeserver, hold proxy, door, admin UI
./install/torhaus harness install  # the gateway and a harness at work in it
```

Nothing in the installer runs as root or calls `sudo`. A machine needs exactly
three root commands — a user, its lingering, membership in `kvm` — each
documented with what it changes and how to undo it in
[install/ROOT-STEPS.md](install/ROOT-STEPS.md).

## Testing

```sh
tests/run --user torhaus-t2        # wipe that user, install from scratch, check everything
tests/run --user torhaus-t2 030    # one scenario
```

373 assertions today, across a clean install, the image build, a VM boot with
the fence and in-guest agent self-checks, idempotent updates with a deliberately
tampered download, the certificate authority, the Matrix channel — installed
twice, to check that a rebuild does not move the human's password, and killed
outright, to check that it comes back — the harness with its gateway, and a
second sandbox, where a human's three decisions on a held message are played
through, the humans' constitution and the views that show what was said, and the watchman, which restarts what stops and is the one place
that stops and starts an agent. See [tests/README.md](tests/README.md).

## Running the prototypes

Both are built to run as an unprivileged user — no root, no sudo, systemd user
services, a rootless Synapse with no network device.

```sh
# the plain hold
cd poc/matrix-hold && CGO_ENABLED=0 go build -trimpath -o torhaus-demo .

# the encrypted variant (adds the crypto process)
cd poc/matrix-e2ee && cargo build --release
```

`poc/*/deploy/` holds the install scripts and the end-to-end tests. Read the
README in each directory first; both expect a throw-away test user.

## Design

The architecture, the threat model and the open questions are summarised on
[the website](https://torhaus.openbrod.org). Longer design notes are written as
the prototypes answer the questions they raise, and land here as they stabilise.

## Licence

Apache-2.0. See [LICENSE](LICENSE).
