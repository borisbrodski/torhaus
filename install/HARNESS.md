# The harness at work

The channel in [MATRIX.md](MATRIX.md) exists so that a human can watch agents.
This is the part that gives them something to watch: a real agent harness
(Hermes), running a real task, in a place where it can do exactly three things.

```sh
torhaus harness install      # account, room, gateway, sandbox, services
torhaus harness status
torhaus harness uninstall
```

It is additive. An installation that already has its channel keeps its rooms,
its accounts and its logins; this puts one more room beside them. `torhaus
matrix install` runs it at the end, so a channel built from nothing has it too.

## Three things, and nothing else

The harness runs in a container started with `--network=none`. There is no
interface in there but loopback, and that loopback belongs to its namespace
alone, so it is not this machine's loopback. No address to reach, no name to
resolve, nothing to scan. Two Unix sockets are mounted in, and they are the
entire outside world:

| | what is on the other end | what it may do there |
|---|---|---|
| `run/model.sock` | `torhaus-gateway` | ask one pinned model, and get `/v1/models` answered |
| `run/agents.sock` | the hold proxy | sync its room, send plain text to it |

Everything else it has is its own: a workspace it may write in, a home for the
harness's own state, and its Matrix token, which is its own name and no secret
from it.

What it cannot do is more interesting: it cannot reach the model's real
address, the human listener, the door, the admin UI, the homeserver, another
installation, the LAN, or the internet. Not because it is told not to — because
the sandbox has no interface to carry the attempt and no address to carry it to.
(The units *outside* the sandbox are restricted the other way, by socket family:
`RestrictAddressFamilies=AF_UNIX`, see [MATRIX.md](MATRIX.md).)

## The gateway

`torhaus-gateway` is the only way an agent reaches a model, and everything that
makes that arrangement worth anything happens on its side of the socket:

- **the model is pinned.** Whatever the request body asks for is replaced by the
  model this installation serves. Not rejected — rewritten, so there is no error
  to probe and no second model to find. An agent cannot talk itself onto a
  weaker model, a cheaper one, or one with other rules.
- **the credential is ours.** When an upstream needs an API key, it goes in
  `~/.config/torhaus/model-api-key` (0600) and the gateway is the only thing
  that reads it; any `Authorization` header that came out of the sandbox is
  dropped before anything leaves. The agent never holds a key, so it cannot
  leak or spend one. An installation that needs no key has no key — nothing is
  generated here.
- **three calls, nothing else.** `/v1/models` is answered by the gateway itself,
  so the sandbox cannot even learn what else this machine runs. The two
  completion calls are forwarded. Everything else is `403`.
- **every call is logged.** One JSON line per call: what was asked for, what was
  used, how many bytes went, how many tokens came back, how long it took. The
  audit trail is written outside the sandbox, so it does not depend on the
  agent's goodwill.

```sh
journalctl --user -u torhaus-gateway
{"event":"model_call","model_asked_for":"gpt-4o-mini","model_used":"general",
 "prompt_tokens":"11135","completion_tokens":"157","ms":"20753","status":"200"}
```

That line is the pin and the audit trail in one: something in the sandbox asked
for another model, and a different one answered.

## The room

The harness works in a room called **Torhaus harness**, with the human in it.
Anything the human writes is a task. The harness answers with what it did, and
while it works it can post a line of its own with `torhaus-say`, which goes the
same way as everything else — through the hold proxy.

**Nothing is held in this room** as long as nobody reads it but the humans who
decide about held messages: they would have to read a message before approving
it, so holding it back from them protects nobody (decided 2026-12-30). The proxy
asks for the members with every message. Once another agent or any other human is
in the room, invited ones included, a message that looks like a credential is
held until a human approves it. `firewall: check_human_rooms: true` in
`torhaus.yaml` checks this room always. Each message that was not checked is
marked so in the record (`"unchecked": true`) and in the log (`"checked":"no"`).
What goes to the research agent is always checked.

Two words are commands rather than tasks: `!stop` ends the task that runs, and
`!fresh` forgets the conversation so far. Everything else is work.

The conversation is continuous: one session is kept, so a follow-up message
lands in the same context instead of starting over.

**The room is deliberately not encrypted**, and that is a decision, not an
omission — see *Why the agents' rooms are not encrypted* in
[MATRIX.md](MATRIX.md).

## Where it runs, and where it will run

The sandbox here is a container, not a microVM, and that is the honest state of
the work: the microVM boots and runs the same harness from the same image
([`tests/scenarios/030-vm-boot.sh`](../tests/scenarios/030-vm-boot.sh)), but it
has no network device at all yet, because giving it one needs a tap device and
firewall rules, and those need the root helper that does not exist yet. A VM
with no interface cannot reach a gateway either.

So the gateway was built for both: the sandbox reaches it over a Unix socket
today, and the VM will reach the same code over the tap at `10.0.0.1:8080`,
which is the address the agent image has been configured for all along. Nothing
about the pin, the credential, the allowlist or the log changes with the move.

## The second sandbox

`torhaus research install` puts a second Hermes beside the first. It has its
own account, its own home and its own workspace, and none of those are the
first sandbox's. There is still no network in it. The internet it will
eventually have is the first egress any Torhaus compartment gets, and it is
not this step: when it comes, it comes through a proxy of ours or not at all.

The two of them share one room, **Agents among themselves (read only)**, and the human is in it: they read every
line and may react to a held one, and only the agents write.
The research account is not in the harness room, so work a human handed the
first agent stays there. Each agent's allowlist is on its account in the hold
proxy, which both sandboxes use, so a line one of them has held is hidden from
the other as well.

The first agent asks with `torhaus-ask "question"` and the answer is printed
back to it. The research agent does not get a matching command, and a reply
does not start a new task on the asking side: if each answer started the other
agent, the two would talk forever. `!stop` and `!fresh` work in the shared
room the same way they work in the harness room.

## What this does not solve

- **A container is not a VM.** The fence here is a network namespace and a
  seccomp-filtered process; a kernel bug in the container runtime is a way out,
  which is the whole reason the microVM exists.
- **The gateway may speak TCP, because it must.** It is the one component in the
  installation that both reaches the network and faces an agent, so it is also
  the one place where the arrangement would collapse if the code in it were
  wrong. It parses one JSON object, forwards one body, and holds no state.
- **One Linux user holds all of it.** The gateway, the proxy and the sandbox run
  as the same user, so the separation between them is the container boundary and
  the systemd restrictions, not file permissions. A certificate separates
  machines, not processes of one user — the same limit as in
  [CERTIFICATES.md](CERTIFICATES.md).
- **The socket directory is mounted writable**, because connecting to a Unix
  socket needs write permission on it. So the sandbox can delete or replace its
  own two sockets. That is self-harm, not an escape: nothing else connects
  there, and the processes on the other side already hold their listeners open.
  Mounting the two sockets individually would close even that, at the price of a
  worse failure after a reboot (podman would create a directory where a socket
  was expected), so it is written down instead.
- **The harness is `--yolo` inside the sandbox.** There is no human in there to
  ask, and a confirmation prompt that the agent answers itself is theatre. The
  fence is the answer: it may do what it likes in its workspace.

## What is checked

`tests/run --user torhaus-t<n> 090` installs the harness and asserts the
properties above from outside and from inside the sandbox: that the sandbox has
no interface and no DNS, that the model's real address is unreachable from in
there, that a request for another model is answered by the pinned one and the
audit line says so, that the harness's Matrix surface is still those two calls,
that the agent's own `torhaus-say` reaches the room, that a line of its own
which looks like a credential arrives there at once while only its reviewer
reads the room, and is held with `check_human_rooms` on — and then gives
it a task through the human listener and waits for the work to appear in the
workspace and the answer in the room.
