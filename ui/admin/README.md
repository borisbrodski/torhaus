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

## The visual language

The first version drew every part as the same grey card and placed them in the
order they arrived, so the lines crossed each other and nothing could be moved.
What replaced it follows the conventions these pictures already have -- Kiali's
service graph, Grafana's node graph, Datadog's service map, the AWS and Azure
icon sets, the data-flow diagrams of threat modelling, and Cisco's topology
glyphs. They disagree about plenty, and agree about this:

- **The glyph says what a thing is, and so does the silhouette.** A person is
  a pill, the perimeter is a brick course with a doorway (the firewall glyph
  used by the network icon sets), a gateway is an arch, a hold is a sieve, a
  store is a cylinder, an agent is a head with an antenna, research is a
  magnifying glass, a microVM is a rack, the model is a chip, and anything
  else outside is a cloud. Two nodes can share a kind and still look
  different: the edge and the gateway are both doors. Line art, one weight,
  no product logos: `src/icons.jsx` and `src/roles.js`, drawn here rather than
  pulled from an icon package, because the installation must not fetch
  anything at runtime. `node --test src/*.test.js` checks the layout and which
  silhouette a node wears.
- **Colour means state, and nothing else.** Green, amber and red belong to the
  state dot and the card's border. The icon chip carries a low-saturation
  family tint (outside / door / what the installation runs / agents) and
  never a status hue, so a stopped door still looks like a door.
- **What is not ours is drawn as not ours.** The human and the model have a
  dotted outline: the external entity of every data-flow diagram.
- **The trust boundaries are drawn**, because where trust changes is the whole
  question this view exists to answer: a dotted box around the installation,
  and a second one inside it around the agents, labelled with what is true of
  them (`no network`). They are not nodes anyone can touch -- they are the
  bounding box of their members, recomputed, so they follow what they contain.
- **The lines are quiet.** One colour per kind, explained once in the legend
  instead of on every edge; open arrowheads; labels only where something is
  held, or where a human has clicked one end. Selecting a node animates its
  own lines and dims the rest, and the side panel lists what it reaches in
  words.
- **The layout is a pipeline, left to right**, by distance from the human: the
  columns come from the zone the service reports (`src/layout.js`), and the
  order *inside* a column is computed by the barycentre of each node's
  neighbours, swept both ways -- the first half of what a layout engine does,
  which is the half a dozen nodes need, and no new dependency.
- **A human can move anything.** Nodes drag, the position is kept in
  `localStorage` and survives the five-second refresh and a reload, and
  *reset layout* puts them back. The view refits only when the picture changes
  shape, never under a hand that is dragging something.

## What it shows today

- the topology, laid out as the pipeline it is: outside → door → the services
  inside → agents and VMs → what the gateway may reach
- the state of each part, from systemd
- held, approved and rejected counts, and the events behind them
- how many client certificates exist and how many are revoked
- which channels are mutual-TLS, which are internal, and which are blocked

## Settings (the advanced view)

The **SETTINGS** button opens the installation's settings as one YAML file,
`~/.config/torhaus/torhaus.yaml`. The schema,
`internal/config/torhaus.schema.json`, is the single source of truth:

- **The editor** is CodeMirror. Red Hat's YAML language service (the one VS
  Code uses) runs in a web worker, with no process or port of its own, and
  shows problems, hover help and completion from the schema. It only helps.
- **The admin service decides.** It checks the file again with the same
  schema (`internal/config`) and refuses a file with problems. Saving always
  asks for an approver's Matrix login, also on a showroom installation. Each
  save keeps the previous version (the last 20, in `config-versions/`).
- **Where a setting goes** is in the schema. A setting with `x-env` is written
  to `config.env`, where the installer reads it. `x-applies` says when it takes
  effect:
  - `apply`: `torhaus config apply`, or the checkbox when saving.
  - `reinstall`: when that part is installed again.
- **`hermes:`** becomes Hermes' own `config.yaml` when the agents start.
  `hermes.extra` takes anything Torhaus does not know yet, unchecked. The
  named settings win over it. The fence (model, providers, toolsets,
  telemetry) is written last by the harness, and the keys that belong to it
  are refused in `extra` and dropped from the file in any case.
- A first file is made from `config.env`. If the installer or a hand edit
  changes `config.env` later, the view names the settings that drifted.

## Next

- a **busy state for the harness** (asked for 2026-11-30). systemd only knows
  running or failed; "Hermes is mid-task" has to come from the harness itself --
  a line in `~/torhaus-harness/state/harness.json` when a turn starts and ends,
  which the snapshot reads and the node shows as a pulse. The same mechanism
  gives "waiting for a human" on a hold.
- live updates instead of a five-second poll
- a padlock badge on the encrypted hops, the way Kiali marks mTLS, so the
  question "which of these is protected" survives a colour-blind screen
- per-channel message counts over time (a sparkline on each edge)
- a red state when a hold has been waiting too long
