// Which silhouette a node wears. Two nodes can share a kind and still be
// different things: the edge and the gateway are both doors, the harness and
// the research agent are both agents. The id picks the picture when it is one
// of those, and the kind covers the rest.

export function roleOf(node) {
  const id = node?.id || "";
  if (id === "edge") return "wall";
  if (id === "gateway") return "gate";
  if (id === "research") return "search";
  if (id === "model") return "model";
  if (id === "trusted-model") return "judge";
  switch (node?.kind) {
    case "human":
      return "person";
    case "door":
      return "gate";
    case "hold":
      return "filter";
    case "store":
      return "store";
    case "agent":
      return "agent";
    case "vm":
      return "rack";
    case "outside":
      return "cloud";
    case "script":
      return "script";
    case "watch":
      return "watch";
    case "page":
      return "page";
    default:
      return "filter";
  }
}

export const ROLE_LABEL = {
  person: "human",
  wall: "perimeter",
  gate: "gateway",
  filter: "hold",
  store: "store",
  agent: "agent",
  search: "research",
  rack: "microvm",
  model: "untrusted model",
  judge: "trusted model",
  script: "demo script",
  watch: "watchman",
  page: "admin page",
  cloud: "outside",
};

// One hue per role, for the icon chip and the card's left edge. Green, amber
// and red are not here and never will be: they mean state, on the dot and the
// border, so a stopped gateway still looks like a gateway.
export const ROLE_HUE = {
  person: "#e8d5a8", // warm: the one thing here that is not a machine
  wall: "#35bdf6", // the door in: bright blue
  gate: "#22d3ee", // the ways out: cyan
  filter: "#8fa6ff", // the hold: indigo
  store: "#7c8bb8", // the store: slate
  agent: "#c4a6f5", // an agent in a sandbox: violet
  search: "#e29bf0", // the research agent: orchid
  script: "#8d99ad", // a scripted demo program: grey, it is not an agent
  rack: "#a78bfa",
  model: "#f0a6c8", // the untrusted model: pink
  judge: "#5eead4", // the trusted model: teal
  watch: "#f5f0e1", // the watchman: near white, it looks at everything
  page: "#c3d3e8",
  cloud: "#9fb4d2",
};

export const KIND_LABEL = {
  human: "human",
  door: "door",
  hold: "hold proxy",
  store: "store",
  agent: "agent",
  vm: "microvm",
  outside: "outside",
  script: "demo script",
  watch: "watchman",
  page: "admin page",
};
