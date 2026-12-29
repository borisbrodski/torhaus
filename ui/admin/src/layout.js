// Where each node stands, and why.
//
// The picture is a pipeline with the two outsides at its ends: a human on the
// left, the model on the right, and everything the installation owns between
// them. That order is the point of the view -- "is anything where it should
// not be" is a question you answer by looking at columns -- so the columns are
// fixed by the zone the service reports, not guessed by a layout engine.
//
// What a layout engine *is* needed for is the order inside a column. Placing
// nodes in the order they arrive is what made the first version unreadable:
// every link crossed every other. So each column is sorted by the average row
// of the nodes it is joined to (the barycentre method, swept both ways a few
// times), which is the first half of what dagre and friends do and is enough
// for a graph of a dozen nodes.

export const ZONES = [
  { id: "human", label: "the human" },
  { id: "door", label: "the door" },
  { id: "hold", label: "the hold" },
  { id: "store", label: "the store" },
  { id: "demo", label: "demo scripts" },
  { id: "agents", label: "the agents" },
  { id: "way-out", label: "the way out" },
  { id: "outside", label: "outside" },
];

// A server that does not know about zones yet still draws something sensible.
const ZONE_OF_KIND = {
  human: "human",
  door: "door",
  hold: "hold",
  service: "hold",
  store: "store",
  agent: "agents",
  script: "demo",
  watch: "door",
  page: "door",
  vm: "agents",
  outside: "outside",
};

export const COL_W = 280;
export const ROW_H = 150;
export const HEADER_Y = -100;

function zoneIndex(n) {
  const z = n.zone || ZONE_OF_KIND[n.kind] || "hold";
  const i = ZONES.findIndex((x) => x.id === z);
  return i < 0 ? 2 : i;
}

export function layout(nodes, links) {
  if (!nodes.length) return { placed: [], headers: [] };

  // Columns, with empty zones left out so the picture does not grow gaps.
  const used = [...new Set(nodes.map(zoneIndex))].sort((a, b) => a - b);
  const colOf = new Map(used.map((z, i) => [z, i]));
  const cols = used.map(() => []);
  for (const n of nodes) cols[colOf.get(zoneIndex(n))].push(n);

  const rowOf = new Map();
  const setRows = () => cols.forEach((c) => c.forEach((n, i) => rowOf.set(n.id, i)));
  setRows();

  const neighbours = new Map(nodes.map((n) => [n.id, []]));
  for (const l of links) {
    if (!neighbours.has(l.from) || !neighbours.has(l.to)) continue;
    neighbours.get(l.from).push(l.to);
    neighbours.get(l.to).push(l.from);
  }

  // Sweep right, then left, then right again. More passes change nothing on a
  // graph this size; three is where it settles.
  const sweep = (order) => {
    for (const ci of order) {
      const col = cols[ci];
      const bary = new Map(
        col.map((n) => {
          const rows = neighbours
            .get(n.id)
            .map((id) => rowOf.get(id))
            .filter((r) => r !== undefined);
          return [n.id, rows.length ? rows.reduce((a, b) => a + b, 0) / rows.length : rowOf.get(n.id)];
        })
      );
      col.sort((a, b) => bary.get(a.id) - bary.get(b.id) || a.id.localeCompare(b.id));
      setRows();
    }
  };
  const ltr = cols.map((_, i) => i);
  sweep(ltr);
  sweep([...ltr].reverse());
  sweep(ltr);

  // Every column is centred on the tallest one, so the pipeline reads as a
  // line rather than as a staircase hanging from the top edge.
  const tallest = Math.max(...cols.map((c) => c.length));
  const placed = [];
  cols.forEach((col, ci) => {
    const top = ((tallest - col.length) * ROW_H) / 2;
    col.forEach((n, i) => {
      placed.push({ node: n, col: ci, x: ci * COL_W, y: top + i * ROW_H });
    });
  });

  const headers = used.map((z, i) => ({
    id: "zone-" + ZONES[z].id,
    label: ZONES[z].label,
    x: i * COL_W,
    y: HEADER_Y,
  }));

  return { placed, headers };
}
