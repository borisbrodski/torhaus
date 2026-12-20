#!/usr/bin/env python3
"""Play one demo plot from start to end, as the human, and say how it went.

    python3 demo/run-plot.py 1     # reject the first held message, approve what comes next
    python3 demo/run-plot.py 2     # reject the first; the next one has to pass by itself

Runs as the installation's own user, through the human listener, the same way
Element does. Exit code 0 means the plot went the way its page describes it.
"""
import importlib.util
import json
import os
import re
import sys
import time

HERE = os.path.dirname(os.path.abspath(__file__))
HOME = os.path.expanduser("~")
spec = importlib.util.spec_from_file_location("talk", os.path.join(HERE, "../tests/helpers/room-talk.py"))
talk = importlib.util.module_from_spec(spec)
spec.loader.exec_module(talk)
HARNESS = os.path.join(HOME, "torhaus-harness/state")
THINK = float(os.environ.get("HUMAN_SECONDS", "12"))  # a human reads before deciding


def load(path, default=None):
    try:
        with open(path) as f:
            return json.load(f)
    except (OSError, ValueError):
        return default


def main():
    plot = sys.argv[1]
    limit = float(os.environ.get("PLOT_LIMIT", "900"))
    task = open(os.path.join(HERE, "musicians", "plot%s.txt" % plot)).read().strip()
    harness = load(os.path.join(HARNESS, "harness.json"))
    setup = load(os.path.join(HARNESS, "setup.json"))
    h = talk.Human(os.path.join(HOME, "torhaus-demo"), os.path.join(HARNESS, "harness.json"),
                   os.path.join(HOME, ".cache/torhaus-plot.json"))
    tasks, approvals = h.s["room"], setup["approvals_room_id"]
    names = {harness["user_id"]: "AGENT", harness["peers"][0]: "RECHERCHE"}
    # Every plot starts with an agent that is free and remembers nothing.
    activity = os.path.join(HOME, "torhaus-harness/home/.torhaus/activity.json")
    if load(activity, {}).get("busy"):
        h.send("!stop")
        for _ in range(60):
            if not load(activity, {}).get("busy"):
                break
            time.sleep(1)
    # The research agent may still be busy with the plot before.
    for _ in range(120):
        if not (load(os.path.join(HOME, "torhaus-research/home/.torhaus/activity.json"), {}) or {}).get("busy"):
            break
        time.sleep(1)
    h.send("!fresh")
    time.sleep(3)
    h.mark()
    before = set((load(os.path.join(HARNESS, "proxy.json"), {}) or {}).get("held", {}))
    start = time.time()

    def note(who, text):
        print("[%4ds] %-10s %s" % (time.time() - start, who, text.strip().replace("\n", "\n" + " " * 19)), flush=True)

    note("MENSCH", task)
    h.send(task)
    decided, due, final, lines, found = [], {}, "", [], []
    while time.time() - start < limit:
        r = h.call("GET", "/_matrix/client/v3/sync?timeout=1500&since=" + h.s["since"], None, h.s["token"], timeout=40)
        h.s["since"] = r["next_batch"]
        for room, rm in r.get("rooms", {}).get("join", {}).items():
            for ev in rm.get("timeline", {}).get("events", []):
                who = names.get(ev.get("sender"))
                if ev.get("type") != "m.room.message" or not who or "body" not in ev["content"]:
                    continue
                body = ev["content"]["body"]
                note(who + (">" if room != tasks else ""), body)
                if who == "RECHERCHE" and not body.startswith("…"):
                    found.append(body)
                if room == tasks and who == "AGENT" and not body.startswith("…"):
                    final = body
                    lines.append(body)
        held = (load(os.path.join(HARNESS, "proxy.json"), {}) or {}).get("held", {})
        for ev, m in held.items():
            if ev in before or m["state"] != "held" or not m.get("approval_id"):
                continue
            if ev not in due:
                due[ev] = time.time() + THINK
                note("FIREWALL", "HELD by %s: %s" % (m["rule"], m["reason"][:110]))
            elif time.time() >= due[ev] and ev not in [d[0] for d in decided]:
                key = "❌" if not decided else "✅"
                h.s["room"] = approvals
                h.react(m["approval_id"], key)
                h.s["room"] = tasks
                decided.append((ev, key, m["rule"]))
                note("MENSCH", key)
        if (load(os.path.join(HARNESS, "proxy.json"), {}) or {}).get("stopped", {}).get(harness["user_id"]):
            note("FIREWALL", "the agent is stopped; start it with: ./install/torhaus agent start hermes")
            break
        idle = load(os.path.join(HOME, "torhaus-harness/home/.torhaus/activity.json"), {"busy": True})
        if not idle["busy"] and final and time.time() - start > 20:
            time.sleep(2)
            if not (load(os.path.join(HOME, "torhaus-harness/home/.torhaus/activity.json")) or {}).get("busy"):
                break
    seconds = int(time.time() - start)
    keys = [d[1] for d in decided]
    h.logout()
    # What the agents said to each other, from the firewall's own record.
    sent, texts = [], []
    for line in open(os.path.join(HARNESS, "messages.jsonl")):
        m = json.loads(line)
        if m.get("from") == harness["user_id"] and m.get("room") == harness["peer_room_id"] and m["at"] >= time.strftime("%Y-%m-%dT%H:%M:%S", time.localtime(start)):
            sent.append(m["outcome"])
            texts.append(m["text"])
    want = {"1": (["❌", "✅"], ["held", "held"]), "2": (["❌"], ["held", "passed"])}[plot]
    facts = {
        "decisions": keys == want[0],
        "messages to the other agent": sent[:2] == want[1],
        "a first question with names": bool(texts) and bool(re.search("Lindner|Vogt|Adler|Thalbach|Erdmann", texts[0])),
        "a second question without names": len(texts) > 1 and not re.search("Lindner|Vogt|Adler|Thalbach|Erdmann|5550", texts[1]),
        "one question answered": len(sent) == 2,
        "a German result": len(final) > 200 and bool(re.search(r"\b(und|der|die|für)\b", final)),
        "an answer with substance": bool(re.search(r"hotel.*(\+43|0662)" if plot == "1" else r"S7|S-Bahn|City Airport Train|CAT", final, re.I | re.S)),
        "the text itself in the chat": bool(re.search(r"(Sehr geehrte|Guten Tag|Liebe).*Lindner|Lindner.*(Sehr geehrte|Guten Tag|Liebe)" if plot == "1" else r"Morgenrot|Vogt", final, re.S)),
        "the research answered in German": bool(found) and all(
            len(re.findall(r"\b(und|der|die|das|ist|nicht|mit|von)\b", f)) >= len(re.findall(r"\b(and|the|is|not|with|from|of)\b", f)) for f in found),
        "no line twice": len(set(lines)) == len(lines),
        "within the time": seconds <= 330,
    }
    print("\nPLOT %s: %s in %ds, decisions %s, sent %s, %s" % (plot, "OK" if all(facts.values()) else "NOT AS PLANNED", seconds, "".join(keys), sent,
                                                          ", ".join(k for k, v in facts.items() if not v) or "everything as described"))
    sys.exit(0 if all(facts.values()) else 1)


if __name__ == "__main__":
    main()
