// The stations, drawn. Each is a picture of the thing it is: a wall that
// burns, a sealed cell with a machine in it, a hatch, a globe. Everything is
// vector art made here; there is no image file and nothing is loaded from
// anywhere else.
import { PLACES, ROUTES, pathOf } from "./logic.js";
import { t } from "../i18n.js";

const at = (name, inner, cls = "") =>
  `<g id="st-${name}" class="station ${cls}" transform="translate(${PLACES[name][0]} ${PLACES[name][1]})">${inner}</g>`;

const label = (y, title, sub) =>
  `<text class="st-title" y="${y}">${t(title)}</text><text class="st-sub" y="${y + 24}">${t(sub)}</text>`;

const defs = `
<defs>
  <filter id="glow" x="-80%" y="-80%" width="260%" height="260%"><feGaussianBlur stdDeviation="6" result="b"/><feMerge><feMergeNode in="b"/><feMergeNode in="SourceGraphic"/></feMerge></filter>
  <filter id="glow-big" x="-120%" y="-120%" width="340%" height="340%"><feGaussianBlur stdDeviation="16"/></filter>
  <filter id="heat" x="-40%" y="-40%" width="180%" height="180%"><feGaussianBlur stdDeviation="3"/></filter>
  <linearGradient id="flame" x1="0" y1="1" x2="0" y2="0"><stop offset="0" stop-color="#ff3d00"/><stop offset=".45" stop-color="#ff9a1f"/><stop offset=".8" stop-color="#ffe27a"/><stop offset="1" stop-color="#fff6d0" stop-opacity=".0"/></linearGradient>
  <linearGradient id="flame-core" x1="0" y1="1" x2="0" y2="0"><stop offset="0" stop-color="#ffb347"/><stop offset=".7" stop-color="#fff3b0"/><stop offset="1" stop-color="#fff" stop-opacity="0"/></linearGradient>
  <linearGradient id="brick" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#3a2a2a"/><stop offset="1" stop-color="#1d1518"/></linearGradient>
  <pattern id="bricks" width="60" height="40" patternUnits="userSpaceOnUse">
    <rect width="60" height="40" fill="#120c0e"/>
    <rect x="1.5" y="1.5" width="57" height="17" rx="2" fill="url(#brick)"/>
    <rect x="-28.5" y="21.5" width="57" height="17" rx="2" fill="url(#brick)"/>
    <rect x="31.5" y="21.5" width="57" height="17" rx="2" fill="url(#brick)"/>
  </pattern>
  <linearGradient id="wall-heat" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#ff7a1a" stop-opacity=".55"/><stop offset=".35" stop-color="#ff5a00" stop-opacity=".08"/><stop offset="1" stop-color="#ff5a00" stop-opacity=".16"/></linearGradient>
  <radialGradient id="glass" cx=".35" cy=".3" r=".9"><stop offset="0" stop-color="#fff" stop-opacity=".16"/><stop offset=".5" stop-color="#8fb4ff" stop-opacity=".05"/><stop offset="1" stop-color="#000" stop-opacity=".25"/></radialGradient>
  <radialGradient id="orb" cx=".4" cy=".35" r=".8"><stop offset="0" stop-color="#fff"/><stop offset=".35" stop-color="currentColor"/><stop offset="1" stop-color="currentColor" stop-opacity=".0"/></radialGradient>
  <linearGradient id="steel" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#2b3b55"/><stop offset="1" stop-color="#0d1524"/></linearGradient>
</defs>`;

// One tongue of flame, rooted at (x, 0) and rising. Each flickers at its own pace.
function flame(x, h, w, i) {
  const d = `M${-w / 2} 0 C ${-w / 2} ${-h * 0.35}, ${-w * 0.15} ${-h * 0.5}, ${w * 0.05} ${-h} C ${w * 0.3} ${-h * 0.55}, ${w / 2} ${-h * 0.35}, ${w / 2} 0 Z`;
  const dur = (0.7 + ((i * 37) % 60) / 100).toFixed(2);
  const delay = (((i * 53) % 90) / 100).toFixed(2);
  return `<g transform="translate(${x} 0)"><g class="tongue" style="animation-duration:${dur}s;animation-delay:-${delay}s">
    <path d="${d}" fill="url(#flame)"/>
    <path d="${d}" fill="url(#flame-core)" transform="scale(.5 .62)"/></g></g>`;
}

function firewall() {
  const W = 132, top = -235, bottom = 290;
  let top_flames = "";
  for (let i = 0; i < 9; i++) top_flames += flame(-W / 2 + 8 + i * 14.5, 70 + ((i * 29) % 55), 26 + ((i * 7) % 10), i);
  let side = "";
  for (let i = 0; i < 6; i++) {
    const y = top + 50 + i * 84;
    if (Math.abs(y) < 90) continue; // the checkpoint stays clear
    side += `<g transform="translate(${-W / 2 + 2} ${y}) rotate(-28)">${flame(0, 46 + ((i * 17) % 24), 18, i + 11)}</g>`;
    side += `<g transform="translate(${W / 2 - 2} ${y + 34}) rotate(28)">${flame(0, 46 + ((i * 23) % 24), 18, i + 23)}</g>`;
  }
  return at(
    "wall",
    `<rect class="wall-aura" x="${-W / 2 - 40}" y="${top - 90}" width="${W + 80}" height="${bottom - top + 110}" rx="60" filter="url(#glow-big)"/>
     <g class="flames back" filter="url(#heat)" transform="translate(0 ${top})">${top_flames}</g>
     <rect x="${-W / 2}" y="${top}" width="${W}" height="${bottom - top}" rx="6" fill="url(#bricks)" stroke="#5b2a12" stroke-width="2"/>
     <rect x="${-W / 2}" y="${top}" width="${W}" height="${bottom - top}" rx="6" fill="url(#wall-heat)"/>
     <g class="flames" filter="url(#heat)">${side}</g>
     <g class="flames front" transform="translate(0 ${top}) scale(.8 .62)">${top_flames}</g>
     <g class="checkpoint">
       <circle r="54" fill="#070a12" stroke="#ffb066" stroke-width="2"/>
       <circle class="scan-ring" r="44" fill="none" stroke-width="5" stroke-dasharray="16 10"/>
       <circle class="scan-core" r="30"/>
       <path class="shield" d="M0 -20 L17 -12 V4 C17 14 8 20 0 24 C-8 20 -17 14 -17 4 V-12 Z"/>
     </g>
     <text id="verdict" class="verdict" y="-78"></text>
     ${label(330, "THE FIREWALL", "every message is checked here")}`
  );
}

function hex(r) {
  return Array.from({ length: 6 }, (_, i) => {
    const a = (Math.PI / 3) * i + Math.PI / 6;
    return `${(r * Math.cos(a)).toFixed(1)},${(r * Math.sin(a)).toFixed(1)}`;
  }).join(" ");
}

function cell(name, title, sub, extra) {
  return at(
    name,
    `<polygon class="cell-aura" points="${hex(118)}" filter="url(#glow-big)"/>
     <polygon class="cell-shell" points="${hex(104)}"/>
     <polygon class="cell-glass" points="${hex(96)}" fill="url(#glass)"/>
     <g class="orbits">
       <ellipse class="orbit o1" rx="80" ry="26"/>
       <ellipse class="orbit o2" rx="80" ry="26" transform="rotate(60)"/>
       <ellipse class="orbit o3" rx="80" ry="26" transform="rotate(-60)"/>
     </g>
     <g class="robot">
       <line x1="0" y1="-44" x2="0" y2="-58" class="r-line"/><circle cx="0" cy="-62" r="5" class="r-antenna"/>
       <rect x="-36" y="-44" width="72" height="58" rx="16" class="r-head"/>
       <rect x="-27" y="-30" width="54" height="24" rx="12" class="r-visor"/>
       <circle cx="-13" cy="-18" r="6" class="r-eye"/><circle cx="13" cy="-18" r="6" class="r-eye"/>
       <path d="M-12 3 H12" class="r-line"/>
       <path d="M-30 22 Q0 12 30 22 L38 50 H-38 Z" class="r-body"/>
       ${extra}
     </g>
     <g class="chip" transform="translate(0 -128)"><rect x="-62" y="-15" width="124" height="30" rx="15"/><text y="6">${t("STANDBY")}</text></g>
     ${label(152, title, sub)}`,
    "cell"
  );
}

function airlock(name, sub) {
  const spokes = [0, 60, 120].map((a) => `<line x1="-30" y1="0" x2="30" y2="0" transform="rotate(${a})"/>`).join("");
  return at(
    name,
    `<circle class="lock-aura" r="66" filter="url(#glow-big)"/>
     <rect x="-58" y="-70" width="116" height="140" rx="22" fill="url(#steel)" class="lock-frame"/>
     <circle r="46" class="lock-door"/>
     <g class="lock-wheel">${spokes}<circle r="11"/></g>
     <text id="note-${name}" class="verdict small" y="-88"></text>
     ${label(104, "AIRLOCK", sub)}`,
    "lock"
  );
}

// An inference service: a mind outside the perimeter. Which side it is on is
// part of the picture, not a detail: the untrusted one wears a broken warning
// ring, the trusted one a closed ring and a shield.
function mind(name, k, trust, title, sub) {
  const pts = [[-34, -18], [-8, -40], [22, -32], [40, -6], [28, 26], [-4, 38], [-34, 18], [0, -4], [-16, 8], [16, 8]];
  const links = [[0, 1], [1, 2], [2, 3], [3, 4], [4, 5], [5, 6], [6, 0], [7, 0], [7, 1], [7, 2], [7, 3], [8, 6], [8, 5], [8, 7], [9, 7], [9, 4], [9, 3], [8, 9]];
  const r = 74 * k;
  const ring = trust === "trusted"
    ? `<circle r="${r + 9}" class="trust-ring"/>`
    : `<circle r="${r + 9}" class="trust-ring" stroke-dasharray="14 9"/>`;
  const mark = trust === "trusted"
    ? `<path d="M-7 -8 L0 -11 L7 -8 V0 C7 5 3 8 0 10 C-3 8 -7 5 -7 0 Z"/><path d="M-3 0 L-1 3 L4 -3" class="tick"/>`
    : `<path d="M0 -10 L10 8 H-10 Z"/><path d="M0 -3 V3 M0 6 V6.5" class="tick"/>`;
  const w = 50 + 12.6 * t(trust.toUpperCase()).length; // the German word is longer
  return at(
    name,
    `<circle class="mind-aura" r="${r + 18}" filter="url(#glow-big)"/>
     ${ring}
     <circle r="${r}" class="mind-shell"/>
     <g transform="scale(${k})">
       <g class="synapses">${links.map(([a, b], i) => `<line x1="${pts[a][0]}" y1="${pts[a][1]}" x2="${pts[b][0]}" y2="${pts[b][1]}" style="animation-delay:-${(i * 0.23).toFixed(2)}s"/>`).join("")}</g>
       <g class="neurons">${pts.map(([x, y], i) => `<circle cx="${x}" cy="${y}" r="${i === 7 ? 7 : 4.5}" style="animation-delay:-${(i * 0.31).toFixed(2)}s"/>`).join("")}</g>
     </g>
     <g class="trust-pill" transform="translate(0 ${r + 6})"><rect x="${-w / 2}" y="-14" width="${w}" height="28" rx="14"/>
       <g class="trust-mark" transform="translate(${-w / 2 + 20} 0)">${mark}</g>
       <text x="11" y="5.5">${t(trust.toUpperCase())}</text></g>
     ${label(r + 50, title, sub)}`,
    `mind ${trust}`
  );
}

function globe() {
  return at(
    "web",
    `<circle class="web-aura" r="92" filter="url(#glow-big)"/>
     <circle r="70" class="globe-shell"/>
     <g class="globe-lines">
       <ellipse rx="70" ry="24"/><ellipse rx="70" ry="50"/><line x1="-70" y1="0" x2="70" y2="0"/>
       <ellipse class="meridian m1" rx="24" ry="70"/><ellipse class="meridian m2" rx="50" ry="70"/><line x1="0" y1="-70" x2="0" y2="70"/>
     </g>
     ${label(118, "THE WEB", "outside · listed sites only")}`
  );
}

function human() {
  return at(
    "human",
    `<circle class="op-aura" r="84" filter="url(#glow-big)"/>
     <circle r="72" class="op-ring"/><circle r="60" class="op-ring thin"/>
     <circle cy="-16" r="19" class="op-body"/>
     <path d="M-36 40 C-36 10 -18 6 0 6 C18 6 36 10 36 40 Z" class="op-body"/>
     <path d="M-22 -18 A22 22 0 0 1 22 -18" class="op-set"/><rect x="-27" y="-22" width="8" height="15" rx="3" class="op-ear"/><rect x="19" y="-22" width="8" height="15" rx="3" class="op-ear"/>
     ${label(112, "THE HUMAN", "in charge · decides what is held")}`
  );
}

function gate() {
  return at(
    "gate",
    `<rect class="gate-aura" x="-80" y="-150" width="160" height="270" rx="60" filter="url(#glow-big)"/>
     <path class="gate-frame" d="M-74 118 V-60 A74 74 0 0 1 74 -60 V118 H50 V-58 A50 50 0 0 0 -50 -58 V118 Z" fill="url(#steel)"/>
     <path class="gate-opening" d="M-50 118 V-58 A50 50 0 0 1 50 -58 V118 Z"/>
     <g class="gate-bars">${[-30, -10, 10, 30].map((x) => `<line x1="${x}" y1="-80" x2="${x}" y2="118"/>`).join("")}</g>
     <rect class="gate-scan" x="-50" y="0" width="100" height="5"/>
     ${label(152, "THE GATE", "the only way in")}`
  );
}

function judge() {
  return at(
    "judge",
    `<circle class="judge-aura" r="58" filter="url(#glow-big)"/>
     <polygon class="judge-gem" points="0,-48 38,-8 0,48 -38,-8"/>
     <polyline class="judge-facet" points="-38,-8 0,5 38,-8"/><line class="judge-facet" x1="0" y1="-48" x2="0" y2="48"/>
     <text id="note-judge" class="verdict small" x="62" y="-22" style="text-anchor:start"></text>
     <text class="st-title" x="-62" y="-6" style="text-anchor:end">${t("THE ARBITER")}</text>
     <text class="st-sub" x="-62" y="18" style="text-anchor:end">${t("asks the trusted AI: does this keep the constitution?")}</text>`
  );
}

function watch() {
  return at(
    "watch",
    `<circle r="50" class="radar"/><circle r="32" class="radar thin"/><circle r="14" class="radar thin"/>
     <path class="sweep" d="M0 0 L50 0 A50 50 0 0 0 35.4 -35.4 Z"/>
     ${label(84, "THE WATCHMAN", "restarts what falls")}`
  );
}

export function scene() {
  const conduits = Object.entries(ROUTES)
    .map(([id, pts]) => `<path id="c-${id.replace(">", "-")}" class="conduit" d="${pathOf(pts)}"/><path class="conduit-flow" data-c="${id}" d="${pathOf(pts)}"/>`)
    .join("");
  return `<svg id="svg" viewBox="0 0 1920 1080" xmlns="http://www.w3.org/2000/svg">
    ${defs}
    <g class="perimeter">
      <rect x="300" y="84" width="1290" height="868" rx="46"/>
      <text x="1560" y="934" style="text-anchor:end">${t("TORHAUS PERIMETER")}</text>
    </g>
    <g class="conduits">${conduits}</g>
    <g id="bay" transform="translate(866 612)"><text class="bay-title" y="-6">${t("HELD FOR A HUMAN")}</text><g id="bay-slots"></g></g>
    ${watch()}${judge()}${human()}${gate()}
    ${cell("harness", "THE AGENT", "sealed cell · no network", "")}
    ${cell("research", "RESEARCH AGENT", "sealed cell · holds no private data", `<g class="lens" transform="translate(34 30)"><circle r="13"/><line x1="9" y1="9" x2="22" y2="22"/></g>`)}
    ${airlock("lockModel", "one model · every call logged")}
    ${airlock("lockWeb", "listed sites · read only")}
    ${mind("model", 1, "untrusted", "AGENT AI", "the agents think here")}
    ${mind("trusted", 0.78, "trusted", "TRUSTED AI", "checks messages, decides nothing")}
    ${globe()}
    ${firewall()}
    <g id="packets"></g>
  </svg>`;
}
