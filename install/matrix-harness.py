#!/usr/bin/env python3
"""The room in which a real harness works, and the account it works as.

Called by `torhaus harness install` as the installation's own user. It adds to
an existing Matrix channel rather than replacing anything: a new account for
the harness, one new room, and the state the harness and its hold proxy read.

The room is deliberately *not* encrypted. The homeserver is inside the
installation, so encryption there protects nothing from anyone it is not
already protecting against -- and it would cost the one property this room
exists for: that a human can scroll back through everything the agents said,
on any device, at any time, including devices that did not exist while the
work was happening. See install/MATRIX.md.

Held messages go to the approvals room the plain channel already has, so this
adds one room to the human's client, not two.

    python3 matrix-harness.py [--base ~/torhaus-demo] [--dir ~/torhaus-harness]
                              [--model general] [--name "Agent: your tasks"]
"""
import argparse
import hashlib
import hmac
import http.client
import json
import os
import secrets
import socket
import urllib.parse


class UnixHTTP(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__("localhost")
        self.path = path

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
        self.sock.connect(self.path)


class MX:
    def __init__(self, sock, token=""):
        self.sock, self.token = sock, token

    def call(self, method, path, body=None, allow=()):
        c = UnixHTTP(self.sock)
        headers = {"X-Forwarded-For": "127.0.0.1"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        c.request(method, path, body=data, headers=headers)
        r = c.getresponse()
        raw = r.read()
        if r.status // 100 != 2:
            if r.status in allow:
                return {"_status": r.status, "_body": raw.decode(errors="replace")}
            raise SystemExit("matrix %d %s: %s" % (r.status, path, raw[:300].decode(errors="replace")))
        return json.loads(raw) if raw else {}


def esc(s):
    return urllib.parse.quote(s, safe="")


def write_json(path, obj):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = path + ".tmp"
    with open(tmp, "w") as f:
        json.dump(obj, f, indent=1)
    os.chmod(tmp, 0o600)
    os.replace(tmp, path)


def register(anon, secret, localpart):
    """Register one account through Synapse's admin API. Returns None if taken."""
    nonce = anon.call("GET", "/_synapse/admin/v1/register")["nonce"]
    password = secrets.token_hex(24)
    mac = hmac.new(secret.encode(), digestmod=hashlib.sha1)
    mac.update(("%s\x00%s\x00%s\x00%s" % (nonce, localpart, password, "notadmin")).encode())
    out = anon.call("POST", "/_synapse/admin/v1/register", {
        "nonce": nonce,
        "username": localpart,
        "password": password,
        "admin": False,
        "mac": mac.hexdigest(),
    }, allow=(400,))
    if "_status" in out:
        return None
    return {"user_id": out["user_id"], "token": out["access_token"]}


def main():
    ap = argparse.ArgumentParser()
    home = os.path.expanduser("~")
    ap.add_argument("--base", default=os.path.join(home, "torhaus-demo"))
    ap.add_argument("--dir", default=os.path.join(home, "torhaus-harness"))
    ap.add_argument("--model", default="general")
    ap.add_argument("--name", default="Agent: your tasks")
    ap.add_argument("--localpart", default="agent-hermes")
    args = ap.parse_args()

    base_setup = json.load(open(os.path.join(args.base, "state", "setup.json")))
    sock = os.path.join(args.base, "synapse", "run", "main.sock")
    secret = open(os.path.join(args.base, "secrets", "registration-secret")).read().strip()
    th = MX(sock, base_setup["torhaus"]["token"])
    anon = MX(sock)
    approvers = base_setup["approvers"]

    # A reinstall meets its own account from last time. Rather than guess a
    # password for it, the next free name is taken and said out loud.
    agent = None
    for attempt in range(1, 10):
        localpart = args.localpart if attempt == 1 else "%s-%d" % (args.localpart, attempt)
        agent = register(anon, secret, localpart)
        if agent:
            break
        print("account %s exists already, trying the next name" % localpart)
    if not agent:
        raise SystemExit("could not register an account for the harness")

    room = th.call("POST", "/_matrix/client/v3/createRoom", {
        "name": args.name,
        "topic": "Write the agent a task here; it answers here. !stop ends a task, !fresh forgets the conversation. Not encrypted, so you can read it back.",
        "preset": "private_chat",
        "invite": approvers + [agent["user_id"]],
        "power_level_content_override": {
            "users": {u: 50 for u in approvers},
            "redact": 50,
        },
    })["room_id"]
    for user in approvers + [agent["user_id"]]:
        th.call("POST", "/_synapse/admin/v1/join/" + esc(room), {"user_id": user})

    state = os.path.join(args.dir, "state")
    setup = dict(base_setup)
    setup["room_id"] = room
    setup["agents"] = {"hermes": agent}
    # The approvals room of the plain channel, so a held message lands where the
    # human already looks for decisions.
    setup["approvals_room_id"] = base_setup.get("approvals_room_id", "")
    write_json(os.path.join(state, "setup.json"), setup)
    write_json(os.path.join(state, "harness.json"), {
        "name": "hermes",
        "user_id": agent["user_id"],
        "token": agent["token"],
        "room_id": room,
        "approvers": approvers,
        "model": args.model,
    })
    for sub, mode in (("run", 0o700), ("workspace", 0o700), ("home", 0o700), ("bin", 0o700)):
        path = os.path.join(args.dir, sub)
        os.makedirs(path, exist_ok=True)
        os.chmod(path, mode)
    readme = os.path.join(args.dir, "workspace", "README.md")
    if not os.path.exists(readme):
        with open(readme, "w") as f:
            f.write(
                "# The harness's workspace\n\n"
                "Everything an agent does in this installation happens in here. It is the\n"
                "only writable place it has, there is no network in its sandbox, and the\n"
                "only ways out are two Unix sockets: one to a gateway that pins the model,\n"
                "one to a proxy that shows a human what the agent says.\n"
            )
    print("harness room:", room)
    print("harness agent:", agent["user_id"])


if __name__ == "__main__":
    main()
