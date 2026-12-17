import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ReactFlow,
  ReactFlowProvider,
  Background,
  BackgroundVariant,
  Controls,
  MiniMap,
  MarkerType,
  Panel,
  Handle,
  Position,
  useNodesState,
  useReactFlow,
} from "@xyflow/react";
import { layout } from "./layout.js";
import { RoleIcon, roleOf, ROLE_LABEL, KIND_LABEL } from "./icons.jsx";

const API = "/admin/api/snapshot";
const POSITIONS = "torhaus.admin.positions.v1";

const STATE_LABEL = {
  up: "running",
  down: "stopped",
  failed: "failed",
  halted: "stopped by a human",
  unknown: "unknown",
  planned: "planned",
};

// Where a human put a node is a decision; it survives a reload and the
// five-second refresh. Nothing else is kept here, and a browser that refuses
// local storage just gets the computed layout every time.
function readPositions() {
  try {
    return JSON.parse(localStorage.getItem(POSITIONS)) ?? {};
  } catch {
    return {};
  }
}
function writePositions(p) {
  try {
    localStorage.setItem(POSITIONS, JSON.stringify(p));
  } catch {
    /* private window, blocked storage: the picture still works */
  }
}

function TorhausNode({ data, selected }) {
  const h = { isConnectable: false };
  const role = roleOf(data);
  return (
    <div className={`node node-${data.kind} role-${role} state-${data.state} ${selected ? "is-selected" : ""}`}>
      <Handle {...h} id="in-l" type="target" position={Position.Left} />
      <Handle {...h} id="out-l" type="source" position={Position.Left} />
      <Handle {...h} id="in-r" type="target" position={Position.Right} />
      <Handle {...h} id="out-r" type="source" position={Position.Right} />
      <div className="node-ico">
        <RoleIcon node={data} />
      </div>
      <div className="node-body">
        <div className="node-kind">
          <span className="dot" title={STATE_LABEL[data.state] ?? data.state} />
          {ROLE_LABEL[role] ?? KIND_LABEL[data.kind] ?? data.kind}
        </div>
        <div className="node-label">{data.label}</div>
        {data.detail && <div className="node-detail">{data.detail}</div>}
      </div>
    </div>
  );
}

function ZoneHeader({ data }) {
  return <div className="zone-head">{data.label}</div>;
}

// A trust boundary: the dotted box every threat model draws, because the
// interesting question about this installation is not what runs in it but
// where the trust changes. It is not a node anyone can touch -- it is the
// bounding box of what is inside it, recomputed, so it follows the things it
// contains even after a human has dragged them somewhere else.
function Boundary({ data }) {
  return (
    <div className="boundary">
      <span className="boundary-label">{data.label}</span>
    </div>
  );
}

const nodeTypes = { torhaus: TorhausNode, zone: ZoneHeader, boundary: Boundary };

const NODE_W = 200;
const NODE_H = 96;
const GROUPS = [
  {
    id: "b-installation",
    label: "the installation",
    pad: 40,
    member: (n) => n.kind !== "human" && n.kind !== "outside",
  },
  {
    id: "b-agents",
    label: "the agents · no network",
    pad: 18,
    member: (n) => (n.zone ?? "") === "agents",
  },
];

function boundaries(nodes) {
  const out = [];
  for (const g of GROUPS) {
    const mine = nodes.filter((n) => n.type === "torhaus" && g.member(n.data));
    if (mine.length < 2) continue;
    const xs = mine.map((n) => n.position.x);
    const ys = mine.map((n) => n.position.y);
    const ws = mine.map((n) => n.measured?.width ?? NODE_W);
    const hs = mine.map((n) => n.measured?.height ?? NODE_H);
    const x0 = Math.min(...xs) - g.pad;
    const y0 = Math.min(...ys) - g.pad;
    const x1 = Math.max(...mine.map((n, i) => xs[i] + ws[i])) + g.pad;
    const y1 = Math.max(...mine.map((n, i) => ys[i] + hs[i])) + g.pad;
    out.push({
      id: g.id,
      type: "boundary",
      position: { x: x0, y: y0 },
      data: { label: g.label },
      // The size is given, not measured. A node React Flow has not measured is
      // kept invisible, and it only measures the nodes it holds in state --
      // these are derived on every render, so they would never appear.
      width: x1 - x0,
      height: y1 - y0,
      style: { width: x1 - x0, height: y1 - y0 },
      draggable: false,
      selectable: false,
      focusable: false,
      deletable: false,
      // 0 against the nodes' 1. A negative z-index would be the natural way to
      // put a box behind the lines, and it does not work here: it falls behind
      // the canvas background instead, and the box disappears.
      zIndex: 0,
    });
  }
  return out;
}

const EDGE = {
  mtls: { stroke: "#35bdf6", strokeWidth: 2 },
  internal: { stroke: "#5b7ba6", strokeWidth: 2 },
  plain: { stroke: "#8da3c2", strokeWidth: 2, strokeDasharray: "6 5" },
  blocked: { stroke: "#b4443a", strokeWidth: 2, strokeDasharray: "2 6" },
};

function Board({ snap, selected, setSelected }) {
  const [nodes, setNodes, onNodesChange] = useNodesState([]);
  const rf = useReactFlow();
  const moved = useRef(readPositions());
  const shape = useRef("");

  // The snapshot decides what exists; the layout decides where it goes; a
  // position the human chose beats both.
  useEffect(() => {
    if (!snap) return;
    const { placed, headers } = layout(snap.nodes ?? [], snap.links ?? []);
    const next = [
      ...headers.map((h) => ({
        id: h.id,
        type: "zone",
        position: { x: h.x, y: h.y },
        data: { label: h.label },
        draggable: false,
        selectable: false,
        deletable: false,
        zIndex: 1,
      })),
      ...placed.map((p) => ({
        id: p.node.id,
        type: "torhaus",
        position: moved.current[p.node.id] ?? { x: p.x, y: p.y },
        data: p.node,
        deletable: false,
        zIndex: 1,
      })),
    ];
    setNodes((prev) => {
      const live = new Map(prev.map((n) => [n.id, n.position]));
      return next.map((n) =>
        n.type === "torhaus" && live.has(n.id) ? { ...n, position: live.get(n.id) } : n
      );
    });

    // Fit the view when the picture changes shape, not on every refresh --
    // refitting under a human who is dragging something is maddening.
    const ids = next.map((n) => n.id).join("|");
    if (ids !== shape.current) {
      shape.current = ids;
      window.requestAnimationFrame(() => rf.fitView({ padding: 0.18, duration: 300 }));
    }
  }, [snap, rf, setNodes]);

  const onNodeDragStop = useCallback((_, n) => {
    moved.current = { ...moved.current, [n.id]: n.position };
    writePositions(moved.current);
  }, []);

  const resetLayout = useCallback(() => {
    moved.current = {};
    writePositions({});
    if (!snap) return;
    const { placed, headers } = layout(snap.nodes ?? [], snap.links ?? []);
    const byId = new Map([
      ...headers.map((h) => [h.id, { x: h.x, y: h.y }]),
      ...placed.map((p) => [p.node.id, { x: p.x, y: p.y }]),
    ]);
    setNodes((prev) => prev.map((n) => (byId.has(n.id) ? { ...n, position: byId.get(n.id) } : n)));
    window.requestAnimationFrame(() => rf.fitView({ padding: 0.18, duration: 300 }));
  }, [snap, rf, setNodes]);

  // Which side of a node a line leaves and arrives at is decided by where the
  // two nodes are *now*, so a line never doubles back across its own node --
  // including after a human has dragged one somewhere else.
  const edges = useMemo(() => {
    const pos = new Map(nodes.map((n) => [n.id, n.position]));
    const touches = (l) => selected && (l.from === selected.id || l.to === selected.id);
    const any = selected && (snap?.links ?? []).some(touches);
    return (snap?.links ?? []).map((l) => {
      const a = pos.get(l.from);
      const b = pos.get(l.to);
      const fwd = !a || !b || b.x >= a.x;
      const style = EDGE[l.kind] ?? EDGE.internal;
      const dim = any && !touches(l);
      return {
        id: l.id,
        source: l.from,
        target: l.to,
        sourceHandle: fwd ? "out-r" : "out-l",
        targetHandle: fwd ? "in-l" : "in-r",
        type: "smoothstep",
        pathOptions: { borderRadius: 18, offset: 26 },
        // A label on every line is what turned the first version into a
        // thicket. A line carries its meaning in its colour (the legend says
        // which); the words appear when they matter -- something is held, or
        // the human clicked one end of it.
        label: l.held > 0 ? `${l.held} held` : touches(l) ? l.label : undefined,
        // Animation is reserved for the line a human has asked about. Twelve
        // lines crawling at once is noise, and it drowns the one signal that
        // must stay visible: the state dots.
        animated: !!touches(l),
        style: { ...style, opacity: dim ? 0.18 : 1 },
        labelStyle: { fill: "#c3d3e8", fontSize: 11, opacity: dim ? 0.25 : 1 },
        labelBgStyle: { fill: "#060b16", fillOpacity: 0.92 },
        labelBgPadding: [6, 3],
        labelBgBorderRadius: 5,
        markerEnd: { type: MarkerType.Arrow, color: style.stroke, width: 18, height: 18 },
      };
    });
  }, [snap, nodes, selected]);

  // Boundaries are derived, never stored: they are recomputed from where the
  // nodes are now, and React Flow ignores changes for ids the state does not
  // hold, so dragging a node moves the box around it instead of fighting it.
  const flowNodes = useMemo(() => [...boundaries(nodes), ...nodes], [nodes]);

  return (
    <ReactFlow
      nodes={flowNodes}
      edges={edges}
      nodeTypes={nodeTypes}
      onNodesChange={onNodesChange}
      onNodeDragStop={onNodeDragStop}
      onNodeClick={(_, n) => setSelected(n.data?.kind ? n.data : null)}
      onPaneClick={() => setSelected(null)}
      nodesConnectable={false}
      elevateEdgesOnSelect
      minZoom={0.2}
      proOptions={{ hideAttribution: false }}
    >
      <Background variant={BackgroundVariant.Dots} color="#1b2840" gap={26} size={1} />
      <MiniMap
        pannable
        zoomable
        maskColor="rgba(4,7,14,.75)"
        nodeColor={(n) => (n.type === "torhaus" ? "#1a9bff" : "transparent")}
        nodeStrokeWidth={0}
      />
      <Controls position="top-left" showInteractive={false} />
      <Panel position="bottom-left" className="legend">
        <div className="legend-row">
          <i className="l-mtls" /> client certificate
        </div>
        <div className="legend-row">
          <i className="l-internal" /> inside, unix socket
        </div>
        <div className="legend-row">
          <i className="l-plain" /> nothing asked of the caller
        </div>
        <div className="legend-row">
          <i className="l-blocked" /> not possible yet
        </div>
        <button onClick={resetLayout}>reset layout</button>
      </Panel>
    </ReactFlow>
  );
}

export default function App() {
  const [snap, setSnap] = useState(null);
  const [error, setError] = useState(null);
  const [selected, setSelected] = useState(null);

  const load = useCallback(() => {
    fetch(API, { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error("HTTP " + r.status))))
      .then((s) => {
        setSnap(s);
        setError(null);
      })
      .catch((e) => setError(e.message));
  }, []);

  useEffect(() => {
    load();
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [load]);

  // The selected node is re-read from each snapshot, so an open panel shows
  // the state of now and not the state of the click.
  const shown = useMemo(() => {
    if (!selected) return null;
    return (snap?.nodes ?? []).find((n) => n.id === selected.id) ?? selected;
  }, [selected, snap]);

  const counts = snap?.counts ?? {};

  return (
    <div className="app">
      <header>
        <div className="brand">
          Tor<b>haus</b> <span className="sep">·</span> admin
        </div>
        <div className="where">
          {snap ? `installation ${snap.installation}` : "…"}
          {error && <span className="err"> — {error}</span>}
        </div>
        <div className="counters">
          <Counter n={counts.held ?? 0} label="held now" tone={counts.held ? "warn" : "ok"} />
          <Counter n={counts.approved ?? 0} label="approved" />
          <Counter n={counts.rejected ?? 0} label="rejected" tone="bad" />
          {(counts.stopped ?? 0) > 0 && <Counter n={counts.stopped} label="agents stopped" tone="bad" />}
          <Counter n={counts.certificates ?? 0} label="certificates" />
          <Counter n={counts.revoked ?? 0} label="revoked" tone={counts.revoked ? "bad" : undefined} />
        </div>
      </header>

      <main>
        <div className="canvas">
          <ReactFlowProvider>
            <Board snap={snap} selected={shown} setSelected={setSelected} />
          </ReactFlowProvider>
        </div>

        <aside>
          {shown ? (
            <section>
              <div className="panel-head">
                <span className={`panel-ico node-${shown.kind} role-${roleOf(shown)}`}>
                  <RoleIcon node={shown} />
                </span>
                <div>
                  <h2>{shown.label}</h2>
                  <p className="muted">
                    {ROLE_LABEL[roleOf(shown)] ?? KIND_LABEL[shown.kind] ?? shown.kind}
                    {" · "}
                    {STATE_LABEL[shown.state] ?? shown.state}
                  </p>
                </div>
              </div>
              {shown.detail && <p>{shown.detail}</p>}
              <Links snap={snap} id={shown.id} />
              {shown.facts &&
                Object.entries(shown.facts).map(([k, v]) => (
                  <p key={k} className="fact">
                    <span>{k}</span>
                    <code>{v}</code>
                  </p>
                ))}
              <button onClick={() => setSelected(null)}>back to events</button>
            </section>
          ) : (
            <section>
              <h2>Events</h2>
              <p className="muted">every message the rules stopped, and what a human decided</p>
              <ul className="events">
                {(snap?.events ?? []).map((e) => (
                  <li key={e.id} className={`ev ev-${e.kind}`}>
                    <div className="ev-head">
                      <span className="ev-kind">{e.kind}</span>
                      <span className="ev-when">{e.at ? new Date(e.at).toLocaleString() : ""}</span>
                    </div>
                    <div className="ev-who">{e.who}</div>
                    {e.reason && <div className="ev-reason">{e.reason}</div>}
                  </li>
                ))}
                {snap && (snap.events ?? []).length === 0 && (
                  <li className="muted">nothing has been held yet</li>
                )}
              </ul>
            </section>
          )}
        </aside>
      </main>
    </div>
  );
}

// What this node is joined to, in words: the canvas stays readable because
// the detail lives here instead of on every line.
function Links({ snap, id }) {
  const rows = (snap?.links ?? []).filter((l) => l.from === id || l.to === id);
  if (!rows.length) return null;
  const name = (nid) => (snap?.nodes ?? []).find((n) => n.id === nid)?.label ?? nid;
  return (
    <div className="links">
      <h3>reaches</h3>
      {rows.map((l) => (
        <div key={l.id} className={`link link-${l.kind}`}>
          <span className="link-dir">
            {l.from === id ? "→ " : "← "}
            {name(l.from === id ? l.to : l.from)}
          </span>
          <span className="link-how">
            {l.label}
            {l.held > 0 ? ` · ${l.held} held` : ""}
          </span>
        </div>
      ))}
    </div>
  );
}

function Counter({ n, label, tone }) {
  return (
    <div className={`counter ${tone ?? ""}`}>
      <span className="n">{n}</span>
      <span className="l">{label}</span>
    </div>
  );
}
