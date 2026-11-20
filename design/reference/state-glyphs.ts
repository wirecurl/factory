// Run state glyphs. 16x16 view box.
// The frame is the sandbox, the block is the work.
// `stroke` is drawn as a 1.6px outline, `fill` as a solid shape (fill-rule: evenodd).

import { createElement, type SVGProps } from "react";

export type RunState =
  | "queued" | "starting" | "running" | "waiting" | "idle"
  | "sleeping" | "failed" | "interrupted" | "expired";

export type RunBucket = "needs-you" | "working" | "resting" | "ended";

const FRAME = "M5.5 2.5h5a3 3 0 0 1 3 3v5a3 3 0 0 1-3 3h-5a3 3 0 0 1-3-3v-5a3 3 0 0 1 3-3z";
const BLOCK = "M6.6 5.2h2.8a1.4 1.4 0 0 1 1.4 1.4v2.8a1.4 1.4 0 0 1-1.4 1.4H6.6a1.4 1.4 0 0 1-1.4-1.4V6.6a1.4 1.4 0 0 1 1.4-1.4z";

export const STATE_GLYPHS: Record<RunState, {
  bucket: RunBucket;
  label: string;
  stroke: string;
  fill: string;
  dashed?: boolean;   // stroke-dasharray: 1.6 2.4
  pulse?: boolean;    // opacity 1 -> .35 -> 1, 1.8s ease-in-out, off with prefers-reduced-motion
  colorVar: string;   // CSS variable from tokens.css
}> = {
  waiting:     { bucket: "needs-you", label: "Waiting",     stroke: "", fill: "M5.5 2h5A3.5 3.5 0 0 1 14 5.5v5a3.5 3.5 0 0 1-3.5 3.5h-5A3.5 3.5 0 0 1 2 10.5v-5A3.5 3.5 0 0 1 5.5 2zM7.2 4.6h1.6v4.2H7.2zM7.2 9.9h1.6v1.6H7.2z", colorVar: "--state-waiting" },
  running:     { bucket: "working",   label: "Running",     stroke: FRAME, fill: BLOCK, pulse: true, colorVar: "--state-running" },
  starting:    { bucket: "working",   label: "Starting",    stroke: "M2.5 7V5.5a3 3 0 0 1 3-3H7M13.5 9v1.5a3 3 0 0 1-3 3H9", fill: "", pulse: true, colorVar: "--state-starting" },
  queued:      { bucket: "working",   label: "Queued",      stroke: FRAME, fill: "", dashed: true, colorVar: "--state-queued" },
  idle:        { bucket: "resting",   label: "Idle",        stroke: FRAME, fill: "M5.6 9h4.8a.9.9 0 0 1 0 1.8H5.6a.9.9 0 0 1 0-1.8z", colorVar: "--state-idle" },
  sleeping:    { bucket: "resting",   label: "Sleeping",    stroke: "", fill: BLOCK, colorVar: "--state-sleeping" },
  failed:      { bucket: "ended",     label: "Failed",      stroke: FRAME + "M6.2 6.2l3.6 3.6M9.8 6.2l-3.6 3.6", fill: "", colorVar: "--state-failed" },
  interrupted: { bucket: "ended",     label: "Interrupted", stroke: FRAME, fill: "M6 5.6h1.4v4.8H6zM8.6 5.6H10v4.8H8.6z", colorVar: "--state-interrupted" },
  expired:     { bucket: "ended",     label: "Expired",     stroke: FRAME + "M3.4 12.6l9.2-9.2", fill: "", colorVar: "--state-expired" },
};

export const BUCKET_LABELS: Record<RunBucket, string> = {
  "needs-you": "Needs you",
  working: "Working",
  resting: "Resting",
  ended: "Ended",
};

export function StateGlyph({ state, size = 16, ...props }: { state: RunState; size?: number } & SVGProps<SVGSVGElement>) {
  const g = STATE_GLYPHS[state];
  return createElement(
    "svg",
    {
      viewBox: "0 0 16 16",
      width: size,
      height: size,
      role: "img",
      "aria-label": g.label,
      style: { color: `var(${g.colorVar})`, flex: "none", overflow: "visible" },
      className: g.pulse ? "animate-state-pulse" : undefined,
      ...props,
    },
    g.stroke && createElement("path", {
      d: g.stroke, fill: "none", stroke: "currentColor", strokeWidth: 1.6,
      strokeLinecap: "round", strokeLinejoin: "round",
      strokeDasharray: g.dashed ? "1.6 2.4" : undefined,
    }),
    g.fill && createElement("path", { d: g.fill, fill: "currentColor", fillRule: "evenodd" }),
  );
}
