#!/usr/bin/env python3
"""The encrypted pair of rooms, beside the plain ones.

Called by `torhaus matrix install` as the installation's own user. The plain
rooms in ~/torhaus-demo are left alone; this adds a second instance next to
them: two rooms with m.room.encryption turned on, the same accounts, its own
state directory, and the config for the crypto process that holds the agents'
devices and keys outside the sandbox.

    python3 matrix-rooms.py [--base ~/torhaus-demo] [--dir ~/torhaus-e2ee]
"""
import argparse
import http.client
import json
import os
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
    def __init__(self, sock, token):
        self.sock, self.token = sock, token

    def call(self, method, path, body=None):
        c = UnixHTTP(self.sock)
        headers = {
            "Authorization": "Bearer " + self.token,
            # Synapse on a Unix socket has no client address; its login breaks
            # without this header, so every call sends it.
            "X-Forwarded-For": "127.0.0.1",
        }
        data = None
        if body is not None:
            data = json.dumps(body).encode()
            headers["Content-Type"] = "application/json"
        c.request(method, path, body=data, headers=headers)
        r = c.getresponse()
        raw = r.read()
        if r.status // 100 != 2:
            raise SystemExit("matrix %d %s: %s" % (r.status, path, raw[:300].decode()))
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


ENCRYPTION = {
    "type": "m.room.encryption",
    "state_key": "",
    "content": {"algorithm": "m.megolm.v1.aes-sha2"},
}


def main():
    ap = argparse.ArgumentParser()
    home = os.path.expanduser("~")
    ap.add_argument("--base", default=os.path.join(home, "torhaus-demo"))
    ap.add_argument("--dir", default=os.path.join(home, "torhaus-e2ee"))
    args = ap.parse_args()

    base_setup = json.load(open(os.path.join(args.base, "state", "setup.json")))
    sock = os.path.join(args.base, "synapse", "run", "main.sock")
    th = MX(sock, base_setup["torhaus"]["token"])
    agents = base_setup["agents"]
    approvers = base_setup["approvers"]
    members = [a["user_id"] for a in agents.values()] + approvers

    room = th.call("POST", "/_matrix/client/v3/createRoom", {
        "name": "Torhaus demo (encrypted)",
        "topic": "Same demo, end-to-end encrypted. The agents hold no keys.",
        "preset": "private_chat",
        "invite": members,
        "initial_state": [ENCRYPTION],
        # The creator has full power by itself in current room versions and must
        # not be listed here.
        "power_level_content_override": {
            "users": {u: 50 for u in approvers},
            "redact": 50,
        },
    })["room_id"]

    approvals = th.call("POST", "/_matrix/client/v3/createRoom", {
        "name": "Torhaus approvals (encrypted)",
        "topic": "Held messages that wait for your decision. React with ✅ or ❌.",
        "preset": "private_chat",
        "invite": approvers,
        "initial_state": [ENCRYPTION],
        "power_level_content_override": {
            "users": {u: 50 for u in approvers},
            "events_default": 50,
            "invite": 100,
        },
    })["room_id"]

    # Everyone is put in directly, so nothing waits on an invite.
    for user in members:
        th.call("POST", "/_synapse/admin/v1/join/" + esc(room), {"user_id": user})
    for user in approvers:
        th.call("POST", "/_synapse/admin/v1/join/" + esc(approvals), {"user_id": user})

    state = os.path.join(args.dir, "state")
    setup = dict(base_setup)
    setup["room_id"] = room
    setup["approvals_room_id"] = approvals
    write_json(os.path.join(state, "setup.json"), setup)
    for name, acc in agents.items():
        peer = "b" if name == "a" else "a"
        write_json(os.path.join(state, "agent-%s.json" % name), {
            "name": name,
            "user_id": acc["user_id"],
            "token": acc["token"],
            "room_id": room,
            "peer": agents[peer]["user_id"],
        })
    write_json(os.path.join(state, "crypto.json"), {
        "socket": sock,
        "store_dir": os.path.join(args.dir, "crypto"),
        "api_socket": os.path.join(args.dir, "run", "crypto.sock"),
        "reader": "torhaus",
        "accounts": {
            "torhaus": base_setup["torhaus"],
            **{"agent-" + n: a for n, a in agents.items()},
        },
    })
    os.makedirs(os.path.join(args.dir, "run"), exist_ok=True)
    os.chmod(os.path.join(args.dir, "run"), 0o700)
    os.makedirs(os.path.join(args.dir, "crypto"), exist_ok=True)
    os.chmod(os.path.join(args.dir, "crypto"), 0o700)
    print("encrypted rooms:")
    print("  agents:   ", room)
    print("  approvals:", approvals)


if __name__ == "__main__":
    main()
