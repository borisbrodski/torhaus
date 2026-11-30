# The Matrix channel

This is how a human stays in the loop: a homeserver that belongs to the
installation, a proxy that holds flagged agent messages until someone reacts,
two demo agents that talk to each other, and one door from outside.

One command builds all of it, from nothing:

```sh
torhaus matrix install            # again, over an existing one: --force
torhaus matrix status
torhaus matrix uninstall
```

It is deliberately boring to rebuild. An installation that can only be grown by
hand cannot be reasoned about, and a security property that was arranged once in
a shell session is not a property, it is a memory.

## The shape, which is the security

An installation has two sides and they are not symmetric:

| | the human side | the agent side |
|---|---|---|
| how it is reached | TLS, on loopback | a Unix socket |
| who may in | a client certificate from this installation's CA | an agent token |
| what the network sees | nothing — the door speaks for it | nothing |

**The human side has no Unix socket and no plaintext port.** Both existed
earlier, and both were a way around the client certificate for anything running
as this Linux user — an agent process included, because file permissions do not
separate one process of a user from another.

**The agent side cannot speak TCP at all.** Every unit that touches agent
traffic is started with

```ini
RestrictAddressFamilies=AF_UNIX
```

which the kernel enforces through seccomp: the process cannot create an
internet socket, so the human listener, the door, the inference services, the
LAN and the internet are not merely forbidden to it — they are unreachable. A
program cannot lift this off itself, which is the only kind of rule that counts
here ([[Threat Model]]: the model is the attacker).

The homeserver goes one step further: it runs in a container with
`--network=none` and talks through a Unix socket, so it has no network stack to
use. The crypto process, which holds the agents' Matrix devices and keys, runs
the same way — it needs a loopback for the HTTP client inside it, and gets one
that belongs to nobody else.

## The door

One listener faces the network: `torhaus-edge`, TLS, no client certificate asked
of the caller — see [CERTIFICATES.md](CERTIFICATES.md). It presents
`CN=edge-from-outside` to the inside, so an internal service always knows that
traffic came from the world, whatever the caller claims about itself.

## Ports

Several installations share a machine, one per Linux user, so the first free
block is taken at install time and written to `~/.config/torhaus/ports.env`.
From then on it stays: an address a human has bookmarked must not move under
them on the next start.

| | default | reachable from |
|---|---|---|
| the door | 18443 | the network |
| Matrix | 18448 | loopback |
| admin UI | 18444 | loopback |

## The human's login

`torhaus matrix install` builds the homeserver from nothing, so the accounts in
it are new every time. The **password is not**: it is written once to
`~/.config/torhaus/human-password.txt` (0600) and used again on every later
install, for the same reason the ports are kept — a person has it written down,
typed into a phone, or noted on a page somewhere, and moving it under them on
every reinstall is a small betrayal each time. `--new-password` throws it away
and makes a fresh one.

The recovery key below is the opposite case: it belongs to an account's
cross-signing identity, so a new account means a new key, always.

What this costs is honest to say: a password that survives a rebuild also
survives the reason for the rebuild. These are test installations with no real
data in them (and their logins are written down on purpose). An installation
that holds something worth protecting should ask for a fresh one — the flag is
there, and making it the default is a one-line change on that day.

## Why the agents' rooms are not encrypted

The room a harness works in ([HARNESS.md](HARNESS.md)) has no encryption, and
that is a decision.

A megolm key is handed to **the devices that exist when a message is sent**.
Being a member of the room from the first day does not help: the room remembers
which accounts joined, not which devices will exist later. A device that appears
afterwards cannot be given the old keys by the homeserver, which never had them,
and will not be given them by the senders, which are long done. The grey
"Unable to decrypt" box is not a bug in anyone's client; it is the design
working.

Key backup and secret storage fix this for **one account across its own
devices**: the first device uploads the room keys, encrypted with a recovery
key, and a later device of the same account restores them. That is why an
installation now makes the recovery key before the human's first login — it is
what carries the history to the next device they add.

What it cannot do is make a room inspectable by someone who was not there. And
that is exactly what an agents' room is for:

- a reviewer added next month must be able to read what was said last month;
- so must a person whose laptop was replaced, and whose key backup was not;
- and the point of the room is a record a human can scroll through, not a
  conversation between the participants.

Against that cost, ask what encryption buys here. The homeserver is **inside
the installation**: same machine, same Linux user, no federation, reachable only
through a Unix socket. The threat model is the model, not the server operator —
and the server operator is the human the room exists for. Encrypting the
agents' traffic hides it from the one party it is addressed to, and from no one
else.

So the rule is:

> **Encrypt what crosses a boundary we do not own. Do not encrypt what has to
> stay readable inside one we do.**

The encrypted pair of rooms stays, and keeps earning its place: it is where a
held message and its text are discussed, and it is the proof that the hold
works with no key anywhere in the sandbox. If encrypted agent rooms are ever
wanted *with* a readable history, the piece that makes it possible already
exists: the crypto process holds the reader account's device outside the
sandbox, it receives every room key at send time, and it can hand a transcript
to a human who arrives later. That is a feature to build, not a property to
hope for.

## The recovery key

Element lets no new session into an encrypted account until it is verified, and
verification needs another verified device or a recovery key. So the
installation makes one **at setup time**, before the human's first login, while
the account still has no identity and nothing can be lost. It lands in
`~/torhaus-demo/secrets/recovery-key.txt` and is printed by `torhaus matrix
status`.

Doing it later costs a reset of the account's cross-signing identity, which
deletes the key backup with it. That is what `torhaus-recovery --reset` is for,
and why it is not the default.

## The harness

The channel is the way in. What works on the other end of it is a real harness
in a sandbox with no network, reaching one pinned model through a gateway that
logs every call: see [HARNESS.md](HARNESS.md). It adds one room, **Torhaus
harness**, and shares the approvals room with the plain channel.

## What is checked

`tests/run --user torhaus-t<n> 080` installs the whole channel from scratch and
asserts the above: that nothing of the human side is reachable from an agent
process, that exactly one listener faces the network, that there is no human
Unix socket to find — and then runs both selftests, so "an agent can actually
work in it" is a test result rather than a claim.

`tests/run --user torhaus-t<n> 090` does the same for the harness and its
gateway, up to giving it a task through the human listener and waiting for the
work to appear.
