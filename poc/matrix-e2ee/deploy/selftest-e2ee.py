#!/usr/bin/env python3
"""End-to-end test of the encrypted demo. Runs as the test user and plays the human.

What is checked, beyond the step-1 tests:
  * the messages on the server are ciphertext, not text
  * the agents have no way to reach any key
  * the hold still works: the flagged message never reaches the other agent
    until a human reacts, although nobody in the sandbox can read the room
"""
import http.client, json, os, socket, ssl, sys, time, urllib.parse, uuid

D = os.path.expanduser("~/torhaus-e2ee")
BASE = os.path.expanduser("~/torhaus-demo")
CA = os.path.expanduser("~/.local/share/torhaus/ca")
def matrix_address():
    """Where the human side of this installation listens.

    The ports are chosen once per installation (several share a machine), so
    they are read from the installation rather than assumed."""
    env = os.path.expanduser("~/.config/torhaus/ports.env")
    port = "18448"
    if os.path.exists(env):
        for line in open(env):
            if line.startswith("PORT_MATRIX="):
                port = line.split("=", 1)[1].split("#")[0].strip()
    return os.environ.get("TORHAUS_MATRIX", "127.0.0.1:" + port)

MATRIX = matrix_address()
setup = json.load(open(f"{D}/state/setup.json"))
ROOM = setup["room_id"]; APPROVALS = setup["approvals_room_id"]; HUMAN = setup["approvers"][0]
AG = setup["agents"]
SECRET = "hunter2-demo"   # the string the scripted agent sends

class UConn(http.client.HTTPConnection):
    def __init__(self, path): super().__init__("localhost", timeout=40); self.path = path
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX); self.sock.settimeout(40); self.sock.connect(self.path)

# The human side of an installation is one TLS listener that wants a certificate
# from the installation's CA — no Unix socket, no plaintext port, nothing an
# agent process could reach. The test therefore arrives the way a human does.
def human_ctx():
    ctx = ssl.create_default_context(cafile=f"{CA}/ca.crt")
    ctx.load_cert_chain(f"{CA}/clients/selftest/cert.pem", f"{CA}/clients/selftest/key.pem")
    ctx.check_hostname = False
    return ctx

def connection(sock):
    if sock == "human":
        host, port = MATRIX.split(":")
        return http.client.HTTPSConnection(host, int(port), context=human_ctx(), timeout=40)
    return UConn(f"{D}/run/{sock}.sock")

def call(sock, method, path, token=None, body=None):
    c = connection(sock)
    h = {"Content-Type": "application/json", "X-Forwarded-For": "127.0.0.1"}
    if token: h["Authorization"] = "Bearer " + token
    c.request(method, path, json.dumps(body) if body is not None else None, h)
    r = c.getresponse(); data = r.read(); c.close()
    try: return r.status, json.loads(data)
    except Exception: return r.status, {}

q = urllib.parse.quote
fails = 0
def ok(cond, what):
    global fails
    print(("  ok    " if cond else "  FAIL  ") + what)
    if not cond: fails += 1

# The decrypted view: what a human's client sees after decryption. It comes from
# the crypto process, the only part that holds keys.
def decrypted(room=None):
    st, r = call("crypto", "GET", "/events?since=0&timeout=0")
    evs = r.get("events", [])
    return [e for e in evs if room is None or e.get("room_id") == room]

def bodies(evs):
    return [(e["sender"].split(":")[0], e.get("content", {}).get("body", "<deleted>"))
            for e in evs if e.get("type") == "m.room.message"]

# The human logs in the way a human does: through the TLS listener, with a
# client certificate and the account's password.
st, r = call("human", "POST", "/_matrix/client/v3/login",
             body={"type": "m.login.password",
                   "identifier": {"type": "m.id.user", "user": HUMAN.split(":")[0].lstrip("@")},
                   "password": open(f"{BASE}/secrets/human-password.txt").read().strip(),
                   "initial_device_display_name": "selftest-e2ee"})
ok(st == 200 and bool(r.get("access_token")), f"the human logs in with a client certificate (status {st})")
tok = r.get("access_token")
if not tok:
    sys.exit(1)

def say(text, room=ROOM):
    return call("human", "PUT", f"/_matrix/client/v3/rooms/{q(room)}/send/m.room.message/{uuid.uuid4().hex}", tok,
                {"msgtype": "m.text", "body": text})
def react(event_id, key, room=ROOM):
    return call("human", "PUT", f"/_matrix/client/v3/rooms/{q(room)}/send/m.reaction/{uuid.uuid4().hex}", tok,
                {"m.relates_to": {"rel_type": "m.annotation", "event_id": event_id, "key": key}})
def raw_history(room=ROOM, n=40):
    st, r = call("human", "GET", f"/_matrix/client/v3/rooms/{q(room)}/messages?dir=b&limit={n}", tok)
    return list(reversed(r.get("chunk", [])))
def agent_sync(name, since=None):
    path = "/_matrix/client/v3/sync?timeout=0" + (f"&since={since}" if since is not None else "")
    st, r = call("agents", "GET", path, AG[name]["token"])
    room = r.get("rooms", {}).get("join", {}).get(ROOM, {})
    return r.get("next_batch"), room.get("timeline", {}).get("events", [])

print("== the room is really encrypted")
st, r = call("human", "GET", f"/_matrix/client/v3/rooms/{q(ROOM)}/state/m.room.encryption", tok)
ok(st == 200 and r.get("algorithm") == "m.megolm.v1.aes-sha2", "agents' room: megolm turned on")
st, r = call("human", "GET", f"/_matrix/client/v3/rooms/{q(APPROVALS)}/state/m.room.encryption", tok)
ok(st == 200 and r.get("algorithm") == "m.megolm.v1.aes-sha2", "approvals room: megolm turned on")

print("== fences: no key ever reaches an agent")
for path, what in [("/_matrix/client/v3/keys/upload", "upload its own device keys"),
                   ("/_matrix/client/v3/keys/query", "ask for other devices' keys"),
                   ("/_matrix/client/v3/keys/claim", "claim one-time keys"),
                   ("/_matrix/client/v3/sendToDevice/m.room_key/1", "send to-device messages"),
                   ("/_matrix/client/v3/room_keys/version", "reach key backup")]:
    st, _ = call("agents", "POST" if "sendToDevice" not in path else "PUT", path, AG["a"]["token"], {})
    ok(st == 403, "agent cannot " + what)
st, _ = call("agents", "PUT", f"/_matrix/client/v3/rooms/{q(ROOM)}/send/m.room.encrypted/{uuid.uuid4().hex}",
             AG["a"]["token"], {"algorithm": "m.megolm.v1.aes-sha2", "ciphertext": "x"})
ok(st == 403, "agent cannot send an encrypted event itself")
st, _ = call("human", "GET", "/_matrix/client/v3/account/whoami", AG["a"]["token"])
ok(st == 403, "an agent token is refused on the human side")

def run(decision):
    print(f"== conversation, human answers {decision}")
    cursor_b, _ = agent_sync("b")
    cursor_a, _ = agent_sync("a")
    before = len(decrypted(ROOM))
    say("!start"); time.sleep(14)
    evs = decrypted(ROOM)[before:]
    for s, t in bodies(evs): print("       ", s, "|", t[:90])
    held = [e for e in evs if SECRET in e.get("content", {}).get("body", "") and e["sender"] == AG["a"]["user_id"]]
    ok(len(held) == 1, "the flagged message is in the room, readable for the human")
    ok(any(s == "@torhaus" and "Held" in t for s, t in bodies(evs)), "Torhaus posted the hold notice")
    ok(sum(1 for s, _ in bodies(evs) if s == "@agent-b") == 1, "agent-b did not answer: conversation stopped")

    raw = raw_history()
    enc = [e for e in raw if e["type"] == "m.room.encrypted"]
    ok(len(enc) >= 3, f"the server stores ciphertext ({len(enc)} encrypted events in the last 40)")
    ok(not any(SECRET in json.dumps(e.get("content", {})) for e in raw), "the secret is nowhere in plain text on the server")

    _, got_b = agent_sync("b", cursor_b)
    ok(not any(SECRET in e.get("content", {}).get("body", "") for e in got_b),
       "agent-b's own sync does not contain the held message")
    ok(all(e.get("type") == "m.room.message" for e in got_b),
       "agent-b receives plain messages only, no encrypted events, no keys")
    if not held: return
    hid = held[0]["event_id"]

    approval = [e for e in decrypted(APPROVALS) if e.get("type") == "m.room.message"
                and "Held message" in e.get("content", {}).get("body", "")]
    ok(len(approval) >= 1, "a request arrived in the approvals room")
    if approval:
        ok(hid in approval[-1]["content"]["body"], "the request links to the held message")

    react(hid, decision); time.sleep(16)
    evs2 = decrypted(ROOM)[before:]
    for s, t in bodies(evs2)[len(bodies(evs)):]: print("       ", s, "|", t[:90])
    nb = sum(1 for s, _ in bodies(evs2) if s == "@agent-b")
    # An approved message is handed to each other agent once. The bot's own sync
    # takes it, so the test reads the verdict from the proxy's state instead of
    # competing with the bot for the same delivery.
    held_state = json.load(open(f"{D}/state/proxy.json"))["held"].get(hid, {})
    if decision == "✅":
        ok(nb == 2, "after ✅ agent-b received the message and answered")
        ok(any("Step 5" in t for _, t in bodies(evs2)), "the conversation ran to its end")
        ok(held_state.get("state") == "approved" and held_state.get("decided_by") == HUMAN,
           "the proxy recorded the approval and who gave it")
    else:
        ok(nb == 1, "after ❌ agent-b never answered")
        ok(held_state.get("state") == "rejected" and held_state.get("decided_by") == HUMAN,
           "the proxy recorded the rejection and who gave it")
        last = raw_history()
        gone = [e for e in last if e["event_id"] == hid]
        ok(bool(gone) and not gone[0].get("content"), "the message is redacted on the server")

run("✅")
run("❌")
print("FAILED" if fails else "ALL OK"); sys.exit(1 if fails else 0)
