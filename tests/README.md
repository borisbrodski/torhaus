# tests

A test run takes a throw-away user, **deletes everything that belongs to the
installation**, builds it again from nothing, and then asks the result whether
an agent can actually work in it.

```sh
tests/run --user torhaus-t2            # all scenarios, against the working tree
tests/run --user torhaus-t2 030        # one scenario, by prefix
tests/run --user torhaus-t2 --from git # against what is pushed, not what is local
```

The runner refuses any user not named `torhaus-t<n>`. That single rule is what
makes "clear everything" safe to automate; every command a scenario runs goes
through `as_user`, so a scenario cannot touch the host by accident.

## What a scenario is

A shell script in `scenarios/` that sources `lib.sh` and makes assertions:

```sh
. "$(dirname "$0")/../lib.sh"

head1 "install"
out="$(torhaus install)"
assert_contains "firecracker was verified" "$out" "verified firecracker"
assert_file "the kernel is there" "/home/$TEST_USER/.local/share/torhaus/kernels/vmlinux-6.1.141"
scenario_result
```

Helpers: `as_user`, `torhaus`, `assert_ok`, `assert_fails`, `assert_contains`,
`assert_missing`, `assert_file`, `assert_no_file`, `pass`, `fail`, `skip`.
Output is one line per assertion; logs land in
`~/.cache/torhaus/test-runs/<timestamp>/`.

## The scenarios so far

| Scenario | What it establishes |
|---|---|
| `010-clean-install` | a wiped user installs from scratch, every download verified against its pinned hash, nothing system-wide, and the installer contains no path to root at all |
| `020-image-build` | the agent image builds, re-builds, has a sane size, and carries no sudo, no sshd and no credentials |
| `030-vm-boot` | the VM boots, the fence self-test passes 6/6, and the in-guest agent self-check passes — the harness answers, git commits, the workspace is writable |
| `040-update-idempotent` | a second install changes nothing the operator edited, nothing is downloaded twice, and a tampered cache entry is caught by its hash and replaced |
| `050-client-certs` | the installation's CA issues, enforces and revokes: no certificate means no connection, a revoked one stops working at the next handshake |
| `060-edge-door` | the door lets the outside in over plain HTTP and HTTPS without a certificate, asks for none, strips everything a caller claims about itself, and forwards only configured routes |
| `070-admin-ui` | the admin view answers nobody without a certificate, shows this installation, serves nothing a page would read as a list and find `null`, and has no endpoint that changes anything |
| `080-matrix-channel` | `torhaus matrix install` builds the whole human-in-the-loop channel from scratch; the human side has no Unix socket and no plaintext port; an agent process cannot open a TCP socket at all, so neither the Matrix listener, the admin UI, the door nor the internet exists for it; exactly one listener faces the network; and both hold selftests pass, so agents can really work in it; the admin view knows about the harness and the gateway; and a second install builds everything again without moving the human's password; and a homeserver killed outright comes back by itself, which a stale lock used to prevent |
| `090-harness` | a real harness installed in that channel: from inside its sandbox there is no interface but loopback, no DNS and no route to the model's real address; a request for another model is answered by the pinned one and the audit log says so; its Matrix surface is still two calls; its own credential-looking message is held and not shown to the human — and then a task given through the human listener produces the work in the workspace and the answer in the room |
| `100-research` | a second sandbox beside that one, still with no network device, and with one way out that only it has: a fetch gateway that reads listed sites over https (an unlisted site, plain http and the installation's own admin view are refused, the harness sandbox has neither socket nor command, every address is logged); its own workspace, a room both agents and the human are in, the research agent kept out of the harness room, a question answered without a model, a held line that the other sandbox does not receive, and the human's three decisions on a held line: a cross (one fixed sentence to the sender, never the rule), a typed reply (a rejection whose words stay out of the sandbox, also when typed into the agents' room) a typed reply read by the trusted model (a question decides nothing, a clear yes delivers; the model is asked through a gateway of its own, whose socket no sandbox has), a skull (the agent can no longer send, and the admin view says so), a send that waits and returns the one sentence when the human says no, and an agent stopped by Torhaus after five rejections within an hour |
| `105-constitution` | the humans' constitution: the settings page changes it and refuses a text that would switch the check off; a message with a name to the agent with the web is held under its statement and one that breaks nothing passes; the firewall, not the sandbox, counts the questions of a task; messages, web requests and prompts ask for a login; the demo's settings reach the services |
| `110-watchman` | the watchman: it lists every part and checks the door and the homeserver; a part that stops is started again and written down; a part set to stay stopped stays stopped; an agent stopped by a human or by the rejection count is started again from the host, and stopped again with its sandbox; the admin view acts only with a human's own login (a wrong password starts nothing, the password is never logged); none of the control sockets is in a sandbox; the humans' admin room has no agent in it |
| `120-element` | a Matrix client in the browser, as an optional step: a default installation serves none; installed, the door serves the pinned Element Web without asking for a certificate and tells it that the door is its homeserver, with no other homeserver and no guests; the packaged configuration is not served; the client is read and never written; the homeserver and the admin view still answer; uninstalled, the door stops serving it |
| `130-keystore` | the password store: its page behind the door, one click on an open installation, values out of reach of every sandbox |
| `140-settings` | `torhaus.yaml` is the installation: what it names exists, what it does not name does not, an old file is converted and kept, applying it again changes nothing, and a new program restarts what runs it |
| `150-review` | a held push is a pull request, and what the human does with it is the decision; a comment without a decision reaches the agent, which can answer under a name of its own and reach nothing else there; a room without agents tells the humans; the pages load nothing from outside |

## Where this is going

The suite is meant to grow until it covers the installation, the update and the
work the agents do:

- the gateway's remaining halves: the injected briefing, and tool calls held
  until checked (the pin, the allowlist and the audit log are covered by 090)
- the fence with a network device, once the root helper exists: the same
  self-test, with the gateway as the only reachable address
- the harness in the microVM instead of a container, reaching the same gateway
  over the tap
- several harnesses coordinating in one room, with the human reading along
- upgrades between versions, and downgrades that must refuse

A scenario that cannot run yet should `skip` with a reason rather than be left
out, so the gap is visible in every run.
