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
  model: "model",
  cloud: "outside",
};

export const KIND_LABEL = {
  human: "human",
  door: "door",
  hold: "hold proxy",
  store: "store",
  agent: "agent",
  vm: "microvm",
  outside: "outside",
};
