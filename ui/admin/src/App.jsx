import React, { useCallback, useEffect, useMemo, useState } from "react";
import {
  ReactFlow,
  Background,
  Controls,
  MiniMap,
  MarkerType,
  Handle,
  Position,
} from "@xyflow/react";

const API = "/admin/api/snapshot";

// The installation is a short pipeline, so the picture is laid out as one:
// the outside on the left, the door, what runs inside, the agents and VMs, and
// the world the gateway speaks to on the right. No layout engine needed for a
// graph this size, and a fixed place for each kind makes it readable at a
// glance — the point of the view is "is anything where it should not be".
const COLUMN = { human: 0, door: 1, service: 2, agent: 3, vm: 3, outside: 4 };
const COLUMN_X = 300;
const ROW_Y = 150;

function layout(nodes) {
  const perColumn = {};
  return nodes.map((n) => {
    const c = COLUMN[n.kind] ?? 2;
    perColumn[c] = (perColumn[c] ?? 0) + 1;
    return {
      id: n.id,
      type: "torhaus",
      position: { x: c * COLUMN_X, y: (perColumn[c] - 1) * ROW_Y },
      data: n,
    };
  });
}

const STATE_LABEL = {
  up: "running",
  down: "stopped",
  failed: "failed",
  unknown: "unknown",
  planned: "planned",
};

function TorhausNode({ data }) {
  return (
    <div className={`node node-${data.kind} state-${data.state}`}>
      <Handle type="target" position={Position.Left} />
      <div className="node-kind">{data.kind}</div>
      <div className="node-label">{data.label}</div>
      {data.detail && <div className="node-detail">{data.detail}</div>}
      <div className="node-state">
        <span className="dot" /> {STATE_LABEL[data.state] ?? data.state}
      </div>
      <Handle type="source" position={Position.Right} />
    </div>
  );
}

const nodeTypes = { torhaus: TorhausNode };

const EDGE_STYLE = {
  mtls: { stroke: "#35bdf6", strokeWidth: 2 },
  internal: { stroke: "#4b6a93", strokeWidth: 2 },
  plain: { stroke: "#8da3c2", strokeWidth: 2, strokeDasharray: "6 4" },
  blocked: { stroke: "#b4443a", strokeWidth: 2, strokeDasharray: "2 6" },
};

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

  const nodes = useMemo(() => (snap ? layout(snap.nodes ?? []) : []), [snap]);
  const edges = useMemo(
    () =>
      snap
        ? (snap.links ?? []).map((l) => ({
            id: l.id,
            source: l.from,
            target: l.to,
            label: l.held > 0 ? `${l.label} · ${l.held} held` : l.label,
            animated: l.kind === "mtls",
            style: EDGE_STYLE[l.kind] ?? EDGE_STYLE.internal,
            labelStyle: { fill: "#b9c9e0", fontSize: 11 },
            labelBgStyle: { fill: "#0a1020", fillOpacity: 0.85 },
            markerEnd: { type: MarkerType.ArrowClosed, color: (EDGE_STYLE[l.kind] ?? EDGE_STYLE.internal).stroke },
          }))
        : [],
    [snap]
  );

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
          <Counter n={counts.certificates ?? 0} label="certificates" />
          <Counter n={counts.revoked ?? 0} label="revoked" tone={counts.revoked ? "bad" : undefined} />
        </div>
      </header>

      <main>
        <div className="canvas">
          <ReactFlow
            nodes={nodes}
            edges={edges}
            nodeTypes={nodeTypes}
            onNodeClick={(_, n) => setSelected(n.data)}
            fitView
            proOptions={{ hideAttribution: false }}
          >
            <Background color="#1c2a44" gap={28} />
            <MiniMap pannable zoomable maskColor="rgba(4,7,14,.75)" nodeColor={() => "#1a9bff"} />
            <Controls />
          </ReactFlow>
        </div>

        <aside>
          {selected ? (
            <section>
              <h2>{selected.label}</h2>
              <p className="muted">{selected.kind} · {STATE_LABEL[selected.state] ?? selected.state}</p>
              {selected.detail && <p>{selected.detail}</p>}
              {selected.facts &&
                Object.entries(selected.facts).map(([k, v]) => (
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
              <p className="muted">
                every message the rules stopped, and what a human decided
              </p>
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

function Counter({ n, label, tone }) {
  return (
    <div className={`counter ${tone ?? ""}`}>
      <span className="n">{n}</span>
      <span className="l">{label}</span>
    </div>
  );
}
