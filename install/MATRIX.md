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

## What is checked

`tests/run --user torhaus-t<n> 080` installs the whole channel from scratch and
asserts the above: that nothing of the human side is reachable from an agent
process, that exactly one listener faces the network, that there is no human
Unix socket to find — and then runs both selftests, so "an agent can actually
work in it" is a test result rather than a claim.
