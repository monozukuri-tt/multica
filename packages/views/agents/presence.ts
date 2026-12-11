import {
  Activity,
  Archive,
  Circle,
  CircleDot,
  CircleSlash,
  Hourglass,
  PlugZap,
  type IconComponent,
} from "@multica/ui/icons";
import type { AgentAvailability, Workload } from "@multica/core/agents";
import { workStatusTone } from "../common/work-status-icon";

// Visual mapping for the two presence dimensions, kept in matching shape
// so consumers can pick which to render. The two are independent — the
// dot reads only from availabilityConfig, the workload chip reads only
// from workloadConfig.
//
// Color tokens map to project semantic tokens (no hardcoded Tailwind colors):
//
//   AVAILABILITY (drives the dot everywhere a dot appears):
//     online    → success         (green)
//     unstable  → warning         (amber) — pairs with the runtime card's amber
//     offline   → muted-foreground (gray)
//
//   WORKLOAD (drives the optional workload chip on focused surfaces):
//     working   → info            (blue)  has activity
//     queued    → muted           (gray)  waiting for a runtime or capacity
//     idle      → muted           (gray)  nothing on the plate
//
// `failed` / `completed` / `cancelled` deliberately have no top-level visual
// — those are historical context, surfaced via Recent Work + Inbox, not
// list-level summary state.

// Visual-only: dot/text tone + icon. The human-readable word comes from the
// `agents` locale bundle (`availability.*` / `workload.*`), never from here —
// a `label` field inside a translated package is a second, untranslatable
// source of the same string (#7411).
export interface AvailabilityVisual {
  // Background fill for the dot indicator.
  dotClass: string;
  // Foreground colour for the label text alongside the dot.
  textClass: string;
  // Icon used in larger badge contexts (detail header, hover card).
  icon: IconComponent;
}

export const availabilityConfig: Record<AgentAvailability, AvailabilityVisual> = {
  online: {
    dotClass: "bg-success",
    textClass: "text-success",
    icon: CircleDot,
  },
  unstable: {
    dotClass: "bg-warning",
    textClass: "text-warning",
    icon: PlugZap,
  },
  offline: {
    dotClass: "bg-muted-foreground/40",
    textClass: "text-muted-foreground",
    icon: CircleSlash,
  },
  // Lifecycle state, not a runtime state — a retired agent. Gray like
  // offline (it can't take work) but labelled distinctly (via
  // `availability.archived`) so the user reads "this agent is archived", not
  // "temporarily unreachable".
  archived: {
    dotClass: "bg-muted-foreground/40",
    textClass: "text-muted-foreground",
    icon: Archive,
  },
};

// Order used by availability filter chips so colours read in a natural
// progression rather than alphabetical.
export const availabilityOrder: AgentAvailability[] = [
  "online",
  "unstable",
  "offline",
];

export interface WorkloadVisual {
  // Foreground colour for icon + label text.
  textClass: string;
  // Icon used inline.
  icon: IconComponent;
}

export const workloadConfig: Record<Workload, WorkloadVisual> = {
  working: {
    textClass: workStatusTone.running,
    icon: Activity,
  },
  queued: {
    textClass: workStatusTone.waiting,
    icon: Hourglass,
  },
  idle: {
    textClass: "text-muted-foreground",
    icon: Circle,
  },
};

// Order used in any future workload chip group; actionable signals first.
export const workloadOrder: Workload[] = ["working", "queued", "idle"];
