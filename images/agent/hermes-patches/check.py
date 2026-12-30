"""Run while the image is built: do the patches do what they are for?

A run of Torhaus is one user message and hundreds of tool calls, and an agent
that works does not talk. Hermes has to get smaller at every compaction of such
a run. Seen on 2026-12-30: from the second one on it kept everything, first
from the only user message on (patch 1), then from the last sentence the agent
had written (patch 2), and compacted before each step for hours. No model is
needed here: the summary is a word. A list of messages can be given as a file.
"""
import json
import sys

from agent.context_compressor import ContextCompressor


def steps(first, count, talks):
    out = []
    for i in range(first, first + count):
        call = {"id": f"c{i}", "type": "function", "function": {"name": "terminal", "arguments": json.dumps({"command": f"step {i}"})}}
        out.append({"role": "assistant", "content": "I look at it." if talks(i) else "", "tool_calls": [call], "reasoning_content": "thinking " * 40})
        out.append({"role": "tool", "tool_call_id": f"c{i}", "name": "terminal", "content": f"{i} " + "output " * 80})
    return out


def rounds(name, talks, notes=False):
    """Six compactions in one run, 200 steps between them, as one compressor sees them."""
    c = ContextCompressor(model="general", config_context_length=131072, quiet_mode=True)
    c._generate_summary = lambda turns, **kw: "[CONTEXT COMPACTION — REFERENCE ONLY] Earlier turns were compacted.\n" + "what was done " * 200
    messages = [{"role": "user", "content": "## The task\n" + "do it " * 1500}]
    sizes, good = [], True
    for r in range(6):
        messages = messages + steps(r * 200, 200, talks)
        before = len(messages)
        messages = c.compress([dict(m) for m in messages], current_tokens=99000)
        # A summary takes the place of all but the tail, which has its budget.
        good = good and len(messages) < 300 and any("## The task" in str(m.get("content")) for m in messages)
        sizes.append(f"{before}->{len(messages)}")
        if notes:  # as Hermes does while its todo list has open items
            messages.append({"role": "user", "content": "[Your active task list was preserved across context compression]\n- [>] step"})
    print("ok  " if good else "FAIL", f"{name}:", " ".join(sizes))
    return good


results = [
    rounds("a silent agent", lambda i: False),
    rounds("one sentence at the start", lambda i: i == 0),
    rounds("one sentence in the second round", lambda i: i == 210),
    rounds("an agent that talks", lambda i: i % 3 == 0),
    rounds("a silent agent with a todo list", lambda i: False, notes=True),
]


def query_on_stdin():
    """Patch 3: "hermes chat -q -" takes the task from stdin, not from its command line."""
    import io
    import types

    from hermes_cli import main as hermes

    got = {}
    sys.modules["cli"] = types.SimpleNamespace(main=lambda **kw: got.update(kw))
    hermes._has_any_provider_configured = lambda: True
    sys.stdin, before, argv = io.StringIO("the task\nof two lines"), sys.stdin, sys.argv
    sys.argv = ["hermes", "chat", "-Q", "-q", "-"]
    try:
        hermes.main()
    except SystemExit:
        pass
    finally:
        sys.stdin, sys.argv = before, argv
    good = got.get("query") == "the task\nof two lines"
    print("ok  " if good else "FAIL", "the task comes on stdin:", repr(got.get("query")))
    return good


results.append(query_on_stdin())
for path in sys.argv[1:]:
    messages = json.load(open(path))
    c = ContextCompressor(model="general", config_context_length=131072, quiet_mode=True)
    c.compression_count = 1
    c._generate_summary = lambda turns, **kw: "a summary"
    n = len(c.compress(messages, current_tokens=99000))
    print("ok  " if n < len(messages) // 2 else "FAIL", f"{path}: {len(messages)}->{n}")
sys.exit(0 if all(results) else 1)
