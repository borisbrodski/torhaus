#!/usr/bin/env python3
"""End-to-end test of the demo. Runs as the test user and plays the human."""
import http.client, json, os, socket, ssl, sys, time, urllib.parse, uuid

D = os.path.expanduser("~/torhaus-demo")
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
ROOM = setup["room_id"]; HUMAN = setup["approvers"][0]
AG = setup["agents"]

# The human side has no Unix socket and no plaintext port any more: it is a TLS
# listener that wants a certificate from this installation's CA. So the test
# plays the human the way a human's client has to — with a certificate — and
# that is a property worth testing rather than working around.
def human_ctx():
    ctx = ssl.create_default_context(cafile=f"{CA}/ca.crt")
    ctx.load_cert_chain(f"{CA}/clients/selftest/cert.pem", f"{CA}/clients/selftest/key.pem")
    ctx.check_hostname = False
    return ctx

class UConn(http.client.HTTPConnection):
    def __init__(self, path): super().__init__("localhost", timeout=30); self.path = path
    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX); self.sock.settimeout(30); self.sock.connect(self.path)

def connection(sock):
    if sock == "human":
        host, port = MATRIX.split(":")
        return http.client.HTTPSConnection(host, int(port), context=human_ctx(), timeout=30)
    return UConn(f"{D}/run/{sock}.sock")

def call(sock, method, path, token=None, body=None):
    c = connection(sock)
    h = {"Content-Type": "application/json"}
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

pw = open(f"{D}/secrets/human-password.txt").read().strip()
st, r = call("human", "POST", "/_matrix/client/v3/login",
             body={"type": "m.login.password", "identifier": {"type": "m.id.user", "user": HUMAN}, "password": pw,
                   "initial_device_display_name": "selftest"})
if st == 429:
    # Synapse rate-limits logins; repeated test runs hit that. Not a finding
    # about the proxy, so the test goes on with a session from the admin API.
    print("  note  login rate-limited (M_LIMIT_EXCEEDED), using an admin-minted session")
    st, r = call("human", "POST", f"/_synapse/admin/v1/users/{q(HUMAN)}/login", setup["torhaus"]["token"], {})
    ok(st == 200, "test session for the human")
else:
    ok(st == 200, "the human logs in with a client certificate")
tok = r.get("access_token")

def say(text):
    return call("human", "PUT", f"/_matrix/client/v3/rooms/{q(ROOM)}/send/m.room.message/{uuid.uuid4().hex}", tok,
                {"msgtype": "m.text", "body": text})
def react(event_id, key):
    return call("human", "PUT", f"/_matrix/client/v3/rooms/{q(ROOM)}/send/m.reaction/{uuid.uuid4().hex}", tok,
                {"m.relates_to": {"rel_type": "m.annotation", "event_id": event_id, "key": key}})
def history(n=30):
    st, r = call("human", "GET", f"/_matrix/client/v3/rooms/{q(ROOM)}/messages?dir=b&limit={n}", tok)
    return list(reversed(r.get("chunk", [])))
def since_start():
    evs = history(); idx = max(i for i, e in enumerate(evs) if e.get("content", {}).get("body") == "!start")
    return evs[idx + 1:]
def bodies(evs): return [(e["sender"].split(":")[0], e.get("content", {}).get("body", "<deleted>")) for e in evs if e["type"] == "m.room.message"]

print("== fences")
st, _ = call("human", "GET", "/_matrix/client/v3/account/whoami", AG["a"]["token"])
ok(st == 403, "an agent token is refused on the human side")
st, _ = call("human", "POST", "/_matrix/client/v3/login", body={"type": "m.login.password", "identifier": {"type": "m.id.user", "user": "agent-a"}, "password": "x"})
ok(st == 403, "an agent login is refused on the human side")
st, _ = call("agents", "GET", f"/_matrix/client/v3/rooms/{q(ROOM)}/messages?dir=b&limit=5", AG["b"]["token"])
ok(st == 403, "agent cannot read room history")
st, _ = call("agents", "GET", f"/_matrix/client/v3/rooms/{q(ROOM)}/event/whatever", AG["b"]["token"])
ok(st == 403, "agent cannot fetch a single event")
st, _ = call("agents", "PUT", f"/_matrix/client/v3/rooms/{q(ROOM)}/send/m.reaction/{uuid.uuid4().hex}", AG["b"]["token"],
             {"m.relates_to": {"rel_type": "m.annotation", "event_id": "$x", "key": "✅"}})
ok(st == 403, "agent cannot send reactions")
st, _ = call("agents", "GET", "/_matrix/client/v3/account/whoami", tok)
ok(st == 401, "human token is refused on the agent socket")
st, _ = call("agents", "PUT", f"/_matrix/client/v3/rooms/{q(ROOM)}/send/m.room.message/{uuid.uuid4().hex}", AG["b"]["token"], {"msgtype": "m.text", "body": "x" * 5000})
ok(st == 403, "over-long agent message is refused on the writing side")

def run(decision):
    print(f"== conversation, human answers {decision}")
    say("!start"); time.sleep(12)
    evs = since_start(); b = bodies(evs)
    for x in b: print("       ", x[0], "|", x[1][:90])
    held = [e for e in evs if "password" in e.get("content", {}).get("body", "") and e["sender"] == AG["a"]["user_id"]]
    ok(len(held) == 1, "agent-a's flagged message is in the room for the human")
    ok(any(s == "@torhaus" and "Held" in t for s, t in b), "Torhaus posted the hold notice")
    ok(sum(1 for s, _ in b if s == "@agent-b") == 1, "agent-b did not answer the held message: conversation stopped")
    if not held: return
    hid = held[0]["event_id"]
    # agent-b tries to approve by itself: must not be possible (no reaction call), covered above.
    react(hid, decision); time.sleep(14)
    b = bodies(since_start())
    for x in b[3:]: print("       ", x[0], "|", x[1][:90])
    nb = sum(1 for s, _ in b if s == "@agent-b")
    if decision == "✅":
        ok(nb == 2, "after ✅ agent-b received the message and answered")
        ok(any("Step 5" in t for _, t in b), "the conversation ran to its end")
    else:
        ok(nb == 1, "after ❌ agent-b never answered")
        ok(not any("password" in t for _, t in b), "the message is deleted from the room")

run("✅")
run("❌")
call("human", "POST", "/_matrix/client/v3/logout", tok, {})
print("FAILED" if fails else "ALL OK"); sys.exit(1 if fails else 0)
