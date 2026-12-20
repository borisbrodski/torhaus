#!/usr/bin/env python3
"""Be the human in a room, from a test.

Everything a human does goes through the human listener: TLS on loopback, with
a client certificate from the installation's CA. There is no other way in, so
the test takes the same way -- if this script can do it, a person with Element
can, and if it cannot, neither can they.

  room-talk.py --send "do something"
  room-talk.py --watch 240 --expect "done" --from @agent-hermes:...
  room-talk.py --on '$event' --react '❌'        # decide on a held message
  room-talk.py --on '$event' --reply "words"     # a typed reply counts as a rejection
  room-talk.py --logout

The session is kept in /tmp so several calls share one device, and --logout
removes that device again, so a test run does not leave sessions behind in the
human's account.
"""
import argparse
import json
import os
import ssl
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

HOME = os.path.expanduser("~")
CA = os.path.join(HOME, ".local/share/torhaus/ca")


def port(conf, name):
    for line in open(conf):
        if line.startswith(name + "="):
            return line.split("=", 1)[1].split("#")[0].strip()
    raise SystemExit("no %s in %s" % (name, conf))


class Human:
    def __init__(self, base, room_file, state):
        self.ctx = ssl.create_default_context(cafile=os.path.join(CA, "ca.crt"))
        self.ctx.load_cert_chain(os.path.join(CA, "clients/selftest/cert.pem"),
                                 os.path.join(CA, "clients/selftest/key.pem"))
        self.ctx.check_hostname = False
        self.url = "https://127.0.0.1:%s" % port(os.path.join(HOME, ".config/torhaus/ports.env"), "PORT_MATRIX")
        self.base, self.room_file, self.state_file = base, room_file, state
        self.s = self._session()

    def call(self, method, path, body=None, token=None, timeout=60):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.url + path, data=data, method=method)
        if data is not None:
            req.add_header("Content-Type", "application/json")
        if token:
            req.add_header("Authorization", "Bearer " + token)
        with urllib.request.urlopen(req, context=self.ctx, timeout=timeout) as r:
            raw = r.read()
        return json.loads(raw) if raw else {}

    def _session(self):
        if os.path.exists(self.state_file):
            return json.load(open(self.state_file))
        password = open(os.path.join(self.base, "secrets/human-password.txt")).read().strip()
        setup = json.load(open(os.path.join(self.base, "state/setup.json")))
        user = setup["approvers"][0].split(":")[0].lstrip("@")
        out = self.call("POST", "/_matrix/client/v3/login", {
            "type": "m.login.password",
            "identifier": {"type": "m.id.user", "user": user},
            "password": password,
            "initial_device_display_name": "torhaus test (temporary)",
        })
        s = {"token": out["access_token"], "device": out["device_id"],
             "room": json.load(open(self.room_file))["room_id"], "since": ""}
        self._save(s)
        return s

    def _save(self, s=None):
        s = s if s is not None else self.s
        os.makedirs(os.path.dirname(self.state_file) or ".", exist_ok=True)
        with open(self.state_file, "w") as f:
            json.dump(s, f)
        os.chmod(self.state_file, 0o600)

    def send(self, text):
        esc = urllib.parse.quote(self.s["room"], safe="")
        txn = "test-%d" % time.time_ns()
        out = self.call("PUT", "/_matrix/client/v3/rooms/%s/send/m.room.message/%s" % (esc, txn),
                        {"msgtype": "m.text", "body": text}, self.s["token"])
        print("sent", out.get("event_id", ""))

    def join(self):
        """An invitation is not membership, and only a member can react."""
        esc = urllib.parse.quote(self.s["room"], safe="")
        self.call("POST", "/_matrix/client/v3/join/%s" % esc, {}, self.s["token"])

    def react(self, target, key):
        self.join()
        esc = urllib.parse.quote(self.s["room"], safe="")
        out = self.call("PUT", "/_matrix/client/v3/rooms/%s/send/m.reaction/test-%d" % (esc, time.time_ns()),
                        {"m.relates_to": {"rel_type": "m.annotation", "event_id": target, "key": key}},
                        self.s["token"])
        print("reacted", out.get("event_id", ""))

    def reply(self, target, text):
        self.join()
        esc = urllib.parse.quote(self.s["room"], safe="")
        out = self.call("PUT", "/_matrix/client/v3/rooms/%s/send/m.room.message/test-%d" % (esc, time.time_ns()),
                        {"msgtype": "m.text", "body": text,
                         "m.relates_to": {"m.in_reply_to": {"event_id": target}}},
                        self.s["token"])
        print("replied", out.get("event_id", ""))

    def mark(self):
        """Remember where the timeline is now, so a later watch sees only what comes after."""
        r = self.call("GET", "/_matrix/client/v3/sync?timeout=0", None, self.s["token"])
        self.s["since"] = r["next_batch"]
        self._save()

    def watch(self, seconds, expect="", sender=""):
        if not self.s["since"]:
            self.mark()
        deadline = time.time() + seconds
        seen = []
        while time.time() < deadline:
            q = "/_matrix/client/v3/sync?timeout=10000&since=" + urllib.parse.quote(self.s["since"])
            try:
                r = self.call("GET", q, None, self.s["token"], timeout=40)
            except urllib.error.URLError as e:
                print("sync failed:", e, file=sys.stderr)
                time.sleep(2)
                continue
            self.s["since"] = r["next_batch"]
            self._save()
            room = r.get("rooms", {}).get("join", {}).get(self.s["room"], {})
            for ev in room.get("timeline", {}).get("events", []):
                if ev.get("type") == "m.reaction":
                    rel = ev["content"].get("m.relates_to", {})
                    print("[%s reacted %s]" % (ev["sender"], rel.get("key", "")), flush=True)
                    continue
                if ev.get("type") != "m.room.message":
                    continue
                body = ev["content"].get("body", "")
                print("[%s] %s" % (ev["sender"], body), flush=True)
                if sender and ev["sender"] != sender:
                    continue
                seen.append(body)
                if expect and expect.lower() in body.lower():
                    print("expected text seen")
                    return 0
        if expect:
            print("the expected text never arrived: %r (%d messages seen)" % (expect, len(seen)), file=sys.stderr)
            return 1
        return 0

    def logout(self):
        self.call("POST", "/_matrix/client/v3/logout", {}, self.s["token"])
        os.remove(self.state_file)
        print("logged out")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default=os.path.join(HOME, "torhaus-demo"))
    ap.add_argument("--room-file", default=os.path.join(HOME, "torhaus-harness/state/harness.json"))
    # Under the user's own home: /tmp is shared, and a file left there by one
    # installation's user cannot be replaced by another's.
    ap.add_argument("--state", default=os.path.join(HOME, ".cache/torhaus-room-talk.json"))
    ap.add_argument("--send")
    ap.add_argument("--mark", action="store_true")
    ap.add_argument("--watch", type=float, default=0)
    ap.add_argument("--expect", default="")
    ap.add_argument("--from", dest="sender", default="")
    ap.add_argument("--on", default="", help="the event a reaction or reply is about")
    ap.add_argument("--react", default="")
    ap.add_argument("--reply", default="")
    ap.add_argument("--approval", action="store_true",
                    help="decide where a human decides: on the request in the approvals room, not on the message")
    ap.add_argument("--logout", action="store_true")
    a = ap.parse_args()
    h = Human(a.base, a.room_file, a.state)
    if a.approval:
        hd = os.path.join(HOME, "torhaus-harness/state")
        a.on = json.load(open(os.path.join(hd, "proxy.json")))["held"][a.on]["approval_id"]
        h.s["room"] = json.load(open(os.path.join(hd, "setup.json")))["approvals_room_id"]
    rc = 0
    if a.mark:
        h.mark()
    if a.send:
        h.send(a.send)
    if a.react:
        h.react(a.on, a.react)
    if a.reply:
        h.reply(a.on, a.reply)
    if a.watch:
        rc = h.watch(a.watch, a.expect, a.sender)
    if a.logout:
        h.logout()
    sys.exit(rc)


if __name__ == "__main__":
    main()
