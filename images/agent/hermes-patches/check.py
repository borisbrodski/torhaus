"""Run while the image is built: do the patches do what they are for?

A run of Torhaus is one user message and many tool calls. Hermes has to get
smaller at every compaction of it, not only at the first. Seen on 2026-12-30:
from the second one on it kept everything, compacted before each step, and a
night's work took hours longer. No model is needed here: the summary is a word.
"""
import json
import sys

from agent.context_compressor import ContextCompressor


def run(lead, later=()):
    messages = list(lead) + [{"role": "user", "content": "## The task\n" + "do it " * 1500}]
    for i in range(300):
        call = {"id": f"c{i}", "type": "function", "function": {"name": "terminal", "arguments": json.dumps({"command": f"step {i}"})}}
        messages.append({"role": "assistant", "content": "", "tool_calls": [call], "reasoning_content": "thinking " * 40})
        messages.append({"role": "tool", "tool_call_id": f"c{i}", "name": "terminal", "content": "output " * 80})
        if i in later:
            messages.append({"role": "user", "content": "[Your active task list was preserved across context compression]"})
    return messages


bad = 0
summary = {"role": "assistant", "content": "[CONTEXT COMPACTION — REFERENCE ONLY] Earlier turns were compacted."}
for name, messages in (
    ("one task", run([])),
    ("a summary before the task", run([summary])),
    ("a todo note in the middle", run([], later={150})),
):
    for before in (0, 1, 5):
        c = ContextCompressor(model="general", config_context_length=131072, quiet_mode=True)
        c.compression_count = before
        c._generate_summary = lambda turns, **kw: "a summary"
        out = c.compress([dict(m) for m in messages], current_tokens=99000)
        task = any("## The task" in str(m.get("content")) for m in out)
        ok = len(out) < len(messages) * 3 // 4 and (task or name == "a todo note in the middle")
        bad += not ok
        print("ok  " if ok else "FAIL", f"{name}, compaction {before + 1}: {len(messages)} -> {len(out)} messages, the task is {'there' if task else 'in the summary'}")
sys.exit(1 if bad else 0)
