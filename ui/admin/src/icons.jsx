// One glyph per role, drawn here rather than pulled from an icon package.
// An installation that serves this view must not fetch anything at runtime
// (ui/admin/README.md).
//
// The shapes are the ones network diagrams and threat models already use:
// a person, a brick wall with a doorway (the perimeter), an arch (a gateway),
// a sieve, a cylinder, a head with an antenna, a magnifying glass, a rack,
// a chip, a cloud. The glyph says what a thing is, before the label is read.
import React from "react";
import { roleOf } from "./roles.js";

export { roleOf, ROLE_LABEL, KIND_LABEL, ROLE_HUE } from "./roles.js";

const S = {
  width: 22,
  height: 22,
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 1.6,
  strokeLinecap: "round",
  strokeLinejoin: "round",
};

// A person: the one actor outside the installation that is not a machine.
export const HumanIcon = () => (
  <svg {...S}>
    <circle cx="12" cy="8" r="3.4" />
    <path d="M4.8 20c0-3.6 3.2-5.6 7.2-5.6s7.2 2 7.2 5.6" />
  </svg>
);

// A brick wall with a doorway: the perimeter. Cisco and the cloud icon sets
// draw a firewall this way; here it is the edge, the only opening in.
export const WallIcon = () => (
  <svg {...S}>
    <path d="M3 4.2h7.4M13.6 4.2H21M3 8.4h3.6M8.8 8.4h6.4M17.4 8.4H21" />
    <path d="M3 12.6h7.4M13.6 12.6H21" />
    <path d="M3 16.8h3.6M17.4 16.8H21M3 21h18" />
    <path d="M8.6 16.6V21M15.4 16.6V21" />
  </svg>
);

// An arch: a gate you pass, not a wall. The model gateway.
export const GateIcon = () => (
  <svg {...S}>
    <path d="M5 21V9.4" />
    <path d="M19 21V9.4" />
    <path d="M5 9.4C5 5.4 8.1 3 12 3s7 2.4 7 6.4" />
    <path d="M8.2 21v-6h7.6v6" />
    <path d="M12 11.2v2.2" />
  </svg>
);

// A sieve: things go in, not everything comes out. The hold proxies.
export const HoldIcon = () => (
  <svg {...S}>
    <path d="M3.5 5h17l-6.2 7.4V20L9.7 17.6v-5.2z" />
    <path d="M6.4 8.1h11.2M8 11h8" />
  </svg>
);

// The classic data-store cylinder: this is where the rooms actually live.
export const StoreIcon = () => (
  <svg {...S}>
    <ellipse cx="12" cy="6" rx="7" ry="2.8" />
    <path d="M5 6v12c0 1.5 3.1 2.8 7 2.8s7-1.3 7-2.8V6" />
    <path d="M5 12c0 1.5 3.1 2.8 7 2.8s7-1.3 7-2.8" />
  </svg>
);

// A magnifying glass: the research agent. Not a globe — that side has no
// route of its own yet, and a globe would claim one.
export const SearchIcon = () => (
  <svg {...S}>
    <circle cx="10.2" cy="10.2" r="5.5" />
    <path d="M14.3 14.3 20 20" />
  </svg>
);

// A head with an antenna: the thing that acts on its own.
export const AgentIcon = () => (
  <svg {...S}>
    <rect x="4" y="8" width="16" height="11" rx="3" />
    <path d="M12 8V4.5" />
    <circle cx="12" cy="3.4" r="1.2" />
    <circle cx="9" cy="13.2" r="1.1" fill="currentColor" stroke="none" />
    <circle cx="15" cy="13.2" r="1.1" fill="currentColor" stroke="none" />
  </svg>
);

// A rack: a machine of its own, drawn the way a topology diagram draws one.
export const VmIcon = () => (
  <svg {...S}>
    <rect x="4" y="3" width="16" height="18" rx="1.2" />
    <path d="M4 9h16M4 15h16" />
    <circle cx="7" cy="6" r=".7" fill="currentColor" stroke="none" />
    <circle cx="7" cy="12" r=".7" fill="currentColor" stroke="none" />
    <circle cx="7" cy="18" r=".7" fill="currentColor" stroke="none" />
  </svg>
);

// A chip: the model. It sits outside every compartment, so the card stays
// the dashed external entity; the glyph says it is a processor, not a network.
export const ModelIcon = () => (
  <svg {...S}>
    <rect x="7" y="7" width="10" height="10" rx="1.2" />
    <rect x="10" y="10" width="4" height="4" />
    <path d="M9.5 7V3.6M12 7V3.6M14.5 7V3.6M9.5 20.4V17M12 20.4V17M14.5 20.4V17" />
    <path d="M7 9.5H3.6M7 12H3.6M7 14.5H3.6M20.4 9.5H17M20.4 12H17M20.4 14.5H17" />
  </svg>
);

// A cloud: not ours, not here. Anything outside that is not the model.
export const OutsideIcon = () => (
  <svg {...S}>
    <path d="M7.2 19h9.6a4.2 4.2 0 0 0 .5-8.37 5.6 5.6 0 0 0-10.72-1.2A3.9 3.9 0 0 0 7.2 19z" />
  </svg>
);

// A page of lines: a script. It does what it was written to do and nothing
// else; there is no model behind it.
export const ScriptIcon = () => (
  <svg {...S}>
    <path d="M7 3.5h7.5L19 8v12.5H7z" />
    <path d="M14.5 3.5V8H19M10 12h6M10 15h6M10 18h3.5" />
  </svg>
);

// A chip with a tick: the model whose word is taken as advice.
export const JudgeIcon = () => (
  <svg {...S}>
    <rect x="6.5" y="6.5" width="11" height="11" rx="1.4" />
    <path d="M9.4 12.2l1.9 1.9 3.4-3.8" />
    <path d="M9.5 6.5V3.6M14.5 6.5V3.6M9.5 20.4v-2.9M14.5 20.4v-2.9M6.5 9.5H3.6M6.5 14.5H3.6M20.4 9.5h-2.9M20.4 14.5h-2.9" />
  </svg>
);

// An eye: the watchman looks, and tells.
export const WatchIcon = () => (
  <svg {...S}>
    <path d="M2.8 12s3.4-6.2 9.2-6.2 9.2 6.2 9.2 6.2-3.4 6.2-9.2 6.2S2.8 12 2.8 12z" />
    <circle cx="12" cy="12" r="2.7" />
  </svg>
);

// A window with a bar: a page for people.
export const PageIcon = () => (
  <svg {...S}>
    <rect x="3.2" y="4.6" width="17.6" height="14.8" rx="2" />
    <path d="M3.2 9h17.6M6.2 6.8h.01M8.8 6.8h.01M7 12.8h5M7 15.8h8" />
  </svg>
);

const BY_ROLE = {
  page: PageIcon,
  script: ScriptIcon,
  judge: JudgeIcon,
  watch: WatchIcon,
  person: HumanIcon,
  wall: WallIcon,
  gate: GateIcon,
  filter: HoldIcon,
  store: StoreIcon,
  agent: AgentIcon,
  search: SearchIcon,
  rack: VmIcon,
  model: ModelIcon,
  cloud: OutsideIcon,
};

export function RoleIcon({ node, kind }) {
  const I = BY_ROLE[roleOf(node ?? { kind })] ?? HoldIcon;
  return <I />;
}
