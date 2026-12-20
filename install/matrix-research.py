#!/usr/bin/env python3
"""The room the two sandboxes share, and the account the research one uses.

Called by `torhaus research install`. It adds to a channel that already has a
harness: one more account, one more room, and the allowlist that lets each
agent reach that room and nothing past it.

The research account is not invited to the harness room. That room is where a
human may hand the first agent private work, and the research sandbox must not
be able to read it. The shared room is unencrypted, for the same reason the
harness room is: a human has to be able to read it back later.

    python3 matrix-research.py [--base ~/torhaus-demo] [--harness ~/torhaus-harness]
                               [--dir ~/torhaus-research] [--keep]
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
        f.write("\n")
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


def load(path):
    with open(path) as f:
        return json.load(f)


def patch_allowlist(setup_path, hermes, research, shared):
    """Each agent may use the rooms named on its account, and the proxy enforces it."""
    setup = load(setup_path)
    agents = setup.setdefault("agents", {})
    hermes_acc = agents.get("hermes") or {}
    hermes_acc["user_id"] = hermes["user_id"]
    hermes_acc["token"] = hermes["token"]
    hermes_acc["rooms"] = [hermes["room_id"], shared]
    agents["hermes"] = hermes_acc
    agents["research"] = {
        "user_id": research["user_id"],
        "token": research["token"],
        "rooms": [shared],
    }
    write_json(setup_path, setup)


TOPIC = ("The two agents talk here. You can read every line and react to a held one; "
         "only the agents write. Not encrypted, so the history stays readable.")


def power(agents):
    """Agents write, humans read and react. Nobody but Torhaus changes the room."""
    return {
        "users": {a: 10 for a in agents},
        "users_default": 0,
        "events_default": 10,
        "events": {"m.reaction": 0, "m.room.message": 10},
        "state_default": 100,
        "redact": 100,
        "invite": 100,
        "kick": 100,
        "ban": 100,
    }


def main():
    ap = argparse.ArgumentParser()
    home = os.path.expanduser("~")
    ap.add_argument("--base", default=os.path.join(home, "torhaus-demo"))
    ap.add_argument("--harness", default=os.path.join(home, "torhaus-harness"))
    ap.add_argument("--dir", default=os.path.join(home, "torhaus-research"))
    ap.add_argument("--model", default="general")
    ap.add_argument("--name", default="Agents among themselves (read only)")
    ap.add_argument("--localpart", default="agent-research")
    ap.add_argument("--keep", action="store_true",
                    help="the room and the account already exist; only refresh the allowlist")
    args = ap.parse_args()

    hermes_path = os.path.join(args.harness, "state", "harness.json")
    setup_path = os.path.join(args.harness, "state", "setup.json")
    research_path = os.path.join(args.dir, "state", "harness.json")
    hermes = load(hermes_path)
    if not hermes.get("user_id") or not hermes.get("room_id") or not hermes.get("token"):
        raise SystemExit("the harness has no account yet — run: torhaus harness install")

    if args.keep:
        research = load(research_path)
        shared = research["room_id"]
        hermes["peer_room_id"] = shared
        hermes["peers"] = [research["user_id"]]
        write_json(hermes_path, hermes)
        patch_allowlist(setup_path, hermes, research, shared)
        # A room from before the humans' side was read only gets the same rules.
        base_setup = load(os.path.join(args.base, "state", "setup.json"))
        th = MX(os.path.join(args.base, "synapse", "run", "main.sock"), base_setup["torhaus"]["token"])
        state = "/_matrix/client/v3/rooms/" + esc(shared) + "/state/"
        th.call("PUT", state + "m.room.name", {"name": args.name})
        th.call("PUT", state + "m.room.topic", {"topic": TOPIC})
        th.call("PUT", state + "m.room.power_levels", power([hermes["user_id"], research["user_id"]]))
        th.call("PUT", "/_matrix/client/v3/rooms/" + esc(hermes["room_id"]) + "/state/m.room.name", {"name": "Agent: your tasks"})
        print("research room:", shared)
        print("research agent:", research["user_id"])
        return

    base_setup = load(os.path.join(args.base, "state", "setup.json"))
    sock = os.path.join(args.base, "synapse", "run", "main.sock")
    secret = open(os.path.join(args.base, "secrets", "registration-secret")).read().strip()
    th = MX(sock, base_setup["torhaus"]["token"])
    anon = MX(sock)
    approvers = base_setup["approvers"]

    agent = None
    for attempt in range(1, 10):
        localpart = args.localpart if attempt == 1 else "%s-%d" % (args.localpart, attempt)
        agent = register(anon, secret, localpart)
        if agent:
            break
        print("account %s exists already, trying the next name" % localpart)
    if not agent:
        raise SystemExit("could not register an account for the research agent")

    # The research account is invited here and nowhere else. The harness room
    # is not in this list on purpose.
    room = th.call("POST", "/_matrix/client/v3/createRoom", {
        "name": args.name,
        "topic": TOPIC,
        "preset": "private_chat",
        "invite": approvers + [hermes["user_id"], agent["user_id"]],
        "power_level_content_override": power([hermes["user_id"], agent["user_id"]]),
    })["room_id"]
    for user in approvers + [hermes["user_id"], agent["user_id"]]:
        th.call("POST", "/_synapse/admin/v1/join/" + esc(room), {"user_id": user})

    research = {
        "name": "research",
        "role": "research",
        "user_id": agent["user_id"],
        "token": agent["token"],
        "room_id": room,
        "approvers": approvers,
        "peers": [hermes["user_id"]],
        "model": args.model,
    }
    write_json(research_path, research)
    hermes["peer_room_id"] = room
    hermes["peers"] = [agent["user_id"]]
    write_json(hermes_path, hermes)
    patch_allowlist(setup_path, hermes, research, room)

    for sub, mode in (("run", 0o700), ("workspace", 0o700), ("home", 0o700)):
        path = os.path.join(args.dir, sub)
        os.makedirs(path, exist_ok=True)
        os.chmod(path, mode)
    readme = os.path.join(args.dir, "workspace", "README.md")
    if not os.path.exists(readme):
        with open(readme, "w") as f:
            f.write(
                "# The research sandbox\n\n"
                "This workspace belongs to the research agent and to nobody else.\n"
                "There is no network in here, and nothing from the other sandbox is\n"
                "mounted. The only room this agent can reach is the one it shares\n"
                "with the other agent, which a human can read.\n"
            )
    print("research room:", room)
    print("research agent:", agent["user_id"])


if __name__ == "__main__":
    main()
