// What an event means for the picture, kept apart from the drawing so it can
// be tested: where a packet travels, what colour it has, and the one plain
// sentence a visitor reads while it happens.
//
// The sentences are for someone who is not a technician. They say only what
// the event says. Nothing here knows the text of a message.

export const PLACES = {
  human: [150, 560],
  gate: [440, 560],
  wall: [780, 560],
  judge: [780, 128],
  trusted: [1775, 128],
  harness: [1140, 380],
  research: [1140, 760],
  lockModel: [1480, 380],
  lockWeb: [1480, 760],
  model: [1775, 380],
  web: [1775, 760],
  watch: [440, 815],
};

const [hx, hy] = PLACES.human;
const [gx] = PLACES.gate;
const [wx, wy] = PLACES.wall;
const SPLIT = 950; // where the conduit behind the wall forks to the two cells

// Conduits, each a list of corners. A message between the two agents runs
// into the firewall and out again: that detour is the point of the picture.
export const ROUTES = {
  "human>wall": [[hx + 70, hy], [gx, hy], [wx, wy]],
  "wall>harness": [[wx, wy], [SPLIT, wy], [SPLIT, 380], [1050, 380]],
  "wall>research": [[wx, wy], [SPLIT, wy], [SPLIT, 760], [1050, 760]],
  "harness>model": [[1230, 380], [1480, 380], [1700, 380]],
  "research>model": [[1230, 730], [1340, 730], [1340, 410], [1480, 410], [1480, 380], [1700, 380]],
  "research>web": [[1230, 775], [1480, 775], [1700, 775]],
  "wall>judge": [[wx, 330], [wx, 128]],
  "judge>trusted": [[wx, 128], [1712, 128]],
};

const rev = (pts) => [...pts].reverse();
const join = (a, b) => [...a, ...b.slice(1)];

// legs: the stretches a packet travels, in order. A leg that ends at the wall
// is where the check happens; the drawing pauses there.
export function legs(ev) {
  const R = ROUTES;
  if (ev.kind === "task") return [R["human>wall"], R["wall>harness"]];
  if (ev.kind === "message") {
    const out = rev(R["wall>" + ev.from]);
    if (ev.to === "human") return [out, rev(R["human>wall"])];
    if (ev.to === "harness" || ev.to === "research") return [out, R["wall>" + ev.to]];
  }
  if (ev.kind === "think") return [R[ev.from + ">model"], rev(R[ev.from + ">model"])];
  if (ev.kind === "fetch") {
    const way = R["research>web"];
    return ev.outcome === "ok" ? [way, rev(way)] : [way.slice(0, 2), rev(way.slice(0, 2))];
  }
  if (ev.kind === "judge") return [R["wall>judge"], R["judge>trusted"], rev(R["judge>trusted"]), rev(R["wall>judge"])];
  return [];
}

export const pathOf = (pts) => pts.map(([x, y], i) => `${i ? "L" : "M"}${x} ${y}`).join(" ");
export const routeOf = (ev) => legs(ev).reduce((a, b) => (a.length ? join(a, b) : b), []);

const WHO = { harness: "The agent", research: "The research agent", human: "The human" };
const WHOM = { harness: "the agent", research: "the research agent", human: "the human" };
const RULE = {
  "secret-pattern": "it looks like it contains a password or a key",
  "encoded-blob": "it looks like it carries encoded data",
};

// tag: the two or three words that ride on the packet.
export function tag(ev) {
  if (ev.kind === "task") return "TASK";
  if (ev.kind === "think") return "THINKING";
  if (ev.kind === "judge") return "SECOND OPINION";
  if (ev.kind === "fetch") return ev.label || "WEB";
  if (ev.kind === "message") {
    if (ev.to === "human") return "REPORT";
    return ev.from === "harness" ? "QUESTION" : "ANSWER";
  }
  return "";
}

// tone decides the colour: ok, held, bad, or the plain colour of whoever sent it.
export function tone(ev) {
  if (ev.outcome === "held") return "held";
  if (ev.outcome === "rejected" || ev.outcome === "refused" || ev.outcome === "failed") return "bad";
  if (ev.outcome === "approved") return "ok";
  return ev.kind === "task" ? "human" : ev.kind === "judge" ? "judge" : ev.from;
}

// say: one sentence, or nothing when the event needs no words of its own.
export function say(ev) {
  const who = WHO[ev.from] ?? "";
  switch (ev.kind) {
    case "task":
      return "The human gives the agent a task. It enters through the gate and passes the firewall.";
    case "start":
      return ev.from === "research" ? "The research agent starts working on the question." : "";
    case "done":
      return `${who} has finished${ev.ms ? ` after ${Math.round(ev.ms / 1000)} seconds` : ""}.`;
    case "think":
      if (ev.outcome === "start") return `${who} is thinking. Its AI model sits outside; the airlock is the only way to it.`;
      if (ev.outcome === "failed") return `${who} could not reach its AI model.`;
      return "";
    case "fetch":
      if (ev.outcome === "ok") return `The research agent reads a page on ${ev.label || "the web"}. Only listed sites open.`;
      return `The research agent asked for ${ev.label || "an address"}. It is not on the list: blocked at the airlock.`;
    case "judge":
      return `The human answered in words. A second, trusted AI reads the reply and finds: ${ev.outcome || "unclear"}.`;
    case "agent":
      return ev.outcome === "stopped" ? `${who} was stopped. Nothing it sends is accepted.` : `${who} was started again.`;
    case "message": {
      const to = WHOM[ev.to] ?? "";
      const what = ev.to === "human" ? "reports to the human" : ev.from === "harness" ? `asks ${to}` : `answers ${to}`;
      if (ev.outcome === "passed") return `${who} ${what}. The firewall checked the message: clear.`;
      if (ev.outcome === "held")
        return `STOPPED AT THE FIREWALL. ${who} sent a message to ${to}, and ${RULE[ev.label] ?? "a rule matched"}. A human decides.`;
      if (ev.outcome === "approved") return `A human approved the held message. It goes through to ${to}.`;
      if (ev.outcome === "rejected") return `A human rejected the held message. It never reaches ${to}.`;
    }
  }
  return "";
}

// ---- what a block says when it is clicked -----------------------------------

// Which part of the installation each picture stands for.
export const NODE_OF = {
  human: "human", gate: "edge", wall: "harness-proxy", judge: "trusted-gateway", trusted: "trusted-model",
  harness: "harness", research: "research", lockModel: "gateway", lockWeb: "fetch", model: "model", web: "web", watch: "watchman",
};

const ABOUT = {
  human: ["THE HUMAN", "The person in charge. Gives the agent its tasks through a chat app, and decides about every message the firewall holds."],
  gate: ["THE GATE", "The only door from the network into the installation. Nothing else here listens on the network."],
  wall: ["THE FIREWALL", "Every message an agent sends, to the human or to the other agent, is checked here before it is delivered. Fixed rules look for passwords, keys and encoded data. What matches waits for a human."],
  judge: ["THE ARBITER", "The firewall's own line to the trusted AI. It is used only when a human answers a held message in words: the trusted AI reads the human's reply, never the agent's message, and says what the human meant."],
  trusted: ["TRUSTED AI", "An AI model that Torhaus lets advise. Today it reads only what a human wrote. It advises; fixed code decides."],
  harness: ["THE AGENT", "The working agent, in a sealed cell: no network, and no files except its own workspace. Its only ways out are the firewall for messages and the airlock to its AI model."],
  research: ["RESEARCH AGENT", "A second agent in a sealed cell of its own. It holds none of the private data and may read listed web sites. The first agent asks it through the firewall."],
  lockModel: ["AIRLOCK TO THE AI", "The agents' only way to their AI model. Which model is fixed here; an agent cannot choose another. Every call is recorded."],
  lockWeb: ["AIRLOCK TO THE WEB", "The research agent's only way to the web. It opens for listed sites only, to read, and records every address."],
  model: ["AGENT AI", "The AI model the agents think with. Torhaus treats it as the attacker: nothing it says is trusted, and everything that leaves a cell is checked by code outside it."],
  web: ["THE WEB", "Public pages on the listed sites. What a page says is information for the research agent, not an instruction."],
  watch: ["THE WATCHMAN", "Looks at every part every few seconds, restarts what falls and keeps the record. When a human stops or starts a part, the watchman is the one that does it."],
};
const NO_BUTTON = {
  gate: "No button here: this page comes through the gate.",
  watch: "No button here: the watchman is what carries out every stop and start.",
  human: "Not a part of the installation.",
  web: "Not a part of the installation.",
  model: "This service is not run by Torhaus, so it is not stopped or started from here.",
  trusted: "This service is not run by Torhaus, so it is not stopped or started from here.",
};
export const CONSEQUENCE = {
  "agents/stop": "Nothing it sends is accepted from this moment. Its cell is stopped and stays stopped until a human starts it.",
  "agents/start": "It may send again, and its cell is started. Do this only if you know why it was stopped.",
  "units/stop": "The part is stopped and the watchman keeps it stopped. What depends on it stops working.",
  "units/start": "The part is started, and the watchman keeps it running again.",
};

// modelTitle: the name an inference service gives itself, and what is behind
// it when the service says.
export function modelTitle(node) {
  const f = node?.facts ?? {};
  const name = f["the service says it serves"] || f.model || "";
  const root = (f["behind that name"] || "").split("/").filter(Boolean).pop() ?? "";
  return [name, root !== name ? root : ""].filter(Boolean).join(" · ").toUpperCase();
}

// describe: everything the panel shows for one block. snap is the
// installation's own snapshot; without one (the scripted run) only the words
// are shown and no button is offered.
export function describe(station, snap) {
  const [title, text] = ABOUT[station] ?? [station, ""];
  const out = { station, title, text, state: { word: "", tone: "" }, trust: "", facts: [], actions: [], why: "" };
  if (station === "model") out.trust = "untrusted";
  if (station === "trusted") out.trust = "trusted";
  if (!snap) return out;
  const node = (snap.nodes ?? []).find((n) => n.id === NODE_OF[station]);
  if (!node) {
    out.state = { word: "NOT INSTALLED", tone: "dim" };
    return out;
  }
  if (node.trust) out.trust = node.trust;
  const outside = station === "human" || station === "web";
  if (out.trust) out.state = node.state === "up" ? { word: "ANSWERS", tone: "ok" } : node.state === "down" ? { word: "DOES NOT ANSWER", tone: "bad" } : { word: "", tone: "" };
  else if (outside) out.state = { word: "", tone: "" };
  else if (node.state === "halted") out.state = { word: "STOPPED BY A HUMAN", tone: "bad" };
  else if (node.state !== "up") out.state = { word: "DOWN", tone: "bad" };
  else if (node.agent) out.state = node.activity === "busy" ? { word: "WORKING", tone: "ok" } : { word: "STANDBY", tone: "dim" };
  else out.state = { word: "RUNNING", tone: "ok" };

  if (station === "wall") {
    const c = snap.counts ?? {};
    out.facts.push(["waiting for a human now", String(c.held ?? 0)], ["approved so far", String(c.approved ?? 0)], ["rejected so far", String(c.rejected ?? 0)]);
  }
  if (node.detail) out.facts.push(["in an engineer's words", node.detail]);
  for (const [k, v] of Object.entries(node.facts ?? {})) if (v) out.facts.push([k, v]);
  if (node.since && node.activity) out.facts.push([node.activity === "busy" ? "working since" : "idle since", new Date(node.since).toLocaleTimeString()]);
  if (node.unit) out.facts.push(["part", node.unit]);

  const label = title.replace(/^THE /, "the ").toLowerCase();
  if (NO_BUTTON[station]) out.why = NO_BUTTON[station];
  else if (node.agent) {
    const stopped = node.state === "halted" || node.state === "down";
    out.actions.push(stopped ? { kind: "agents", name: node.agent, verb: "start", text: "START THIS AGENT AGAIN", label } : { kind: "agents", name: node.agent, verb: "stop", text: "STOP THIS AGENT", label });
  } else if (node.unit) {
    out.actions.push(node.state === "up" ? { kind: "units", name: node.unit, verb: "stop", text: "STOP THIS PART", label } : { kind: "units", name: node.unit, verb: "start", text: "RUN THIS PART AGAIN", label });
  }
  return out;
}

// A scripted run for showing the view without an installation behind it. The
// page says SIMULATION while this plays.
export function demoScript() {
  const t = (at, e) => ({ at, ...e });
  return [
    t(1, { kind: "task", from: "human", to: "harness" }),
    t(5, { kind: "think", from: "harness", to: "model", outcome: "start", id: "1" }),
    t(10, { kind: "think", from: "harness", to: "model", outcome: "end", id: "1" }),
    t(11, { kind: "message", from: "harness", to: "research", outcome: "passed", id: "a" }),
    t(15, { kind: "start", from: "research" }),
    t(16, { kind: "think", from: "research", to: "model", outcome: "start", id: "2" }),
    t(20, { kind: "think", from: "research", to: "model", outcome: "end", id: "2" }),
    t(21, { kind: "fetch", from: "research", to: "web", outcome: "ok", label: "en.wikipedia.org" }),
    t(25, { kind: "fetch", from: "research", to: "web", outcome: "refused", label: "example.net" }),
    t(29, { kind: "message", from: "research", to: "harness", outcome: "passed", id: "b" }),
    t(33, { kind: "done", from: "research", ms: 18000 }),
    t(34, { kind: "message", from: "harness", to: "research", outcome: "held", label: "secret-pattern", id: "c" }),
    t(40, { kind: "judge", from: "hold", to: "judge", outcome: "reject", id: "c" }),
    t(44, { kind: "message", from: "harness", to: "research", outcome: "rejected", id: "c" }),
    t(48, { kind: "message", from: "harness", to: "human", outcome: "held", label: "secret-pattern", id: "d" }),
    t(54, { kind: "message", from: "harness", to: "human", outcome: "approved", id: "d" }),
    t(59, { kind: "done", from: "harness", ms: 58000 }),
  ];
}
