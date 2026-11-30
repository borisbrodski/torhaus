// One glyph per role, drawn here rather than pulled from an icon package: six
// shapes are not worth a dependency, and an installation that serves this view
// must not fetch anything at runtime (ui/admin/README.md).
//
// They follow the convention every network and threat-model diagram uses: the
// glyph says what a thing *is* (person, door, store, machine, cloud), so the
// kind is readable before the label is.
import React from "react";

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

// A door in a wall, with a handle: something passes through it, and it is the
// only way through. Both the edge and the model gateway are this.
export const DoorIcon = () => (
  <svg {...S}>
    <path d="M3 21h18" />
    <path d="M7 21V4.5A1.5 1.5 0 0 1 8.5 3h7A1.5 1.5 0 0 1 17 4.5V21" />
    <circle cx="14.2" cy="12.4" r="1" fill="currentColor" stroke="none" />
  </svg>
);

// A sieve: things go in, not everything comes out. The hold proxy.
export const HoldIcon = () => (
  <svg {...S}>
    <path d="M3.5 5h17l-6.2 7.4V20L9.7 17.6v-5.2z" />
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

// A head with an antenna: the thing that acts on its own. Agents and harnesses.
export const AgentIcon = () => (
  <svg {...S}>
    <rect x="4" y="8" width="16" height="11" rx="3" />
    <path d="M12 8V4.5" />
    <circle cx="12" cy="3.4" r="1.2" />
    <circle cx="9" cy="13.2" r="1.1" fill="currentColor" stroke="none" />
    <circle cx="15" cy="13.2" r="1.1" fill="currentColor" stroke="none" />
  </svg>
);

// A machine of its own: a box with a box inside it.
export const VmIcon = () => (
  <svg {...S}>
    <rect x="3" y="4.5" width="18" height="15" rx="2.5" />
    <rect x="7.5" y="9" width="9" height="6" rx="1.5" />
    <path d="M3 8.2h18" />
  </svg>
);

// A cloud: not ours, not here. The model, and anything else outside.
export const OutsideIcon = () => (
  <svg {...S}>
    <path d="M7.2 19h9.6a4.2 4.2 0 0 0 .5-8.37 5.6 5.6 0 0 0-10.72-1.2A3.9 3.9 0 0 0 7.2 19z" />
  </svg>
);

const BY_KIND = {
  human: HumanIcon,
  door: DoorIcon,
  hold: HoldIcon,
  store: StoreIcon,
  agent: AgentIcon,
  vm: VmIcon,
  outside: OutsideIcon,
};

export function RoleIcon({ kind }) {
  const I = BY_KIND[kind] ?? HoldIcon;
  return <I />;
}

export const KIND_LABEL = {
  human: "human",
  door: "door",
  hold: "hold proxy",
  store: "store",
  agent: "agent",
  vm: "microvm",
  outside: "outside",
};
