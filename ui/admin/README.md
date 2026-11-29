# The admin UI

A picture of one installation: what is running, how the parts reach each other,
what the rules stopped, and who was let in.

## Why React Flow

The useful part of this view is a **graph**: parts, the channels between them,
and what crosses. [React Flow](https://reactflow.dev) (`@xyflow/react`, MIT) is
the best fit for that — custom nodes are ordinary React components, so a node
can carry a state dot, a counter or a red badge without fighting a canvas API;
edges take labels and animation; panning, zoom and a minimap come for free.

Considered and not chosen: Cytoscape.js (stronger graph algorithms than we
need, weaker custom rendering), vis-network (older API), plain D3 (we would be
writing React Flow), Sigma.js (built for tens of thousands of nodes; an
installation has tens).

**Three conditions came with the yes:**

1. **Exact pins, and the cooldown applies here too.** `package.json` names
   exact versions, no ranges, and each is past the 14-day window — the current
   React Flow release was six days old, so the one before it is pinned instead.
   Thirty-nine packages in all.
2. **It is a build artefact, not a runtime dependency.** The bundle is built
   where npm is, and the installation serves static files. Nothing in the
   trusted path runs npm, and no CDN is contacted at runtime.
3. **It reads; it does not act.** The backend has two endpoints, both GET. A
   view that can also change things is a second control plane, and it would be
   the one reachable from outside. When actions arrive they go through the
   same hold the agents answer to — not through this.

## Shape

```
ui/admin/          this: vite + react + @xyflow/react, built to dist/
cmd/torhaus-admin/ the Go service: /admin/api/snapshot, /admin/api/health, static files
```

The service listens inside the installation with a client certificate
required, like everything else. Humans reach it through the edge, which
presents `edge-from-outside`, so the log says which door a request came
through and the UI can be honest about it.

The snapshot is assembled from what the other parts already write: systemd
unit states, the hold state of the Matrix proxy, the CA directory, the images
and VMs on disk. Nothing is kept in a database of its own yet.

## Build

```sh
cd ui/admin && npm install && npm run build     # -> dist/
```

Then point the service at it: `torhaus-admin -static /path/to/ui/admin/dist`.

## What it shows today

- the topology, laid out as the pipeline it is: outside → door → the services
  inside → agents and VMs → what the gateway may reach
- the state of each part, from systemd
- held, approved and rejected counts, and the events behind them
- how many client certificates exist and how many are revoked
- which channels are mutual-TLS, which are internal, and which are blocked

## Next

- live updates instead of a five-second poll
- the gateway, once it exists: model route, briefing, audit log
- per-channel message counts over time (a sparkline on each edge)
- a red state when a hold has been waiting too long
