import type { WorkflowInfo } from "./types";

// StartPreset is one click-to-start recipe shown in the launch drawer.
// Curated presets cover the demo workflows; any other registered workflow
// still gets a generic empty-input preset so it can be started too.
export interface StartPreset {
  id: string;
  label: string;
  description: string;
  workflow: string;
  version: number;
  input: Record<string, unknown>;
  followUp: string;
  badge?: string;
}

const CURATED: Omit<StartPreset, "id">[] = [
  {
    workflow: "travel-booking",
    version: 1,
    label: "Travel booking — happy path",
    description:
      "Reserves a flight and hotel, waits on a 2s durable timer, then waits for approval before charging and confirming.",
    input: { traveler: "reviewer", failConfirm: false },
    followUp:
      'After about 2 seconds, send the "approval" signal with {"approved": true} from the execution sidebar.',
  },
  {
    workflow: "travel-booking",
    version: 1,
    label: "Travel booking — fail confirmation",
    description:
      "Runs the booking, then fails at confirmation so the saga rolls back the charge, hotel and flight in reverse order.",
    input: { traveler: "reviewer", failConfirm: true },
    followUp:
      'After about 2 seconds, send the "approval" signal with {"approved": true}. Charge succeeds, confirmation fails, and compensation runs.',
    badge: "Saga rollback",
  },
  {
    workflow: "hello",
    version: 1,
    label: "Hello",
    description: "Starts a single greeting activity and completes immediately.",
    input: { name: "reviewer" },
    followUp: "Watch the workflow task, activity and completion stream into the DAG.",
  },
];

export function buildPresets(workflows: WorkflowInfo[]): StartPreset[] {
  const available = new Set(workflows.map((w) => `${w.name}@${w.version}`));
  const presets: StartPreset[] = [];
  const covered = new Set<string>();

  for (const recipe of CURATED) {
    const key = `${recipe.workflow}@${recipe.version}`;
    if (!available.has(key)) continue;
    presets.push({ ...recipe, id: `curated-${recipe.workflow}-${recipe.version}-${presets.length}` });
    covered.add(key);
  }

  for (const wf of [...workflows].sort((a, b) =>
    a.name === b.name ? a.version - b.version : a.name.localeCompare(b.name),
  )) {
    const key = `${wf.name}@${wf.version}`;
    if (covered.has(key)) continue;
    presets.push({
      id: `generic-${wf.name}-${wf.version}`,
      label: `${wf.name} v${wf.version}`,
      description: "Registered workflow without a curated preset. Edit the JSON input if it needs one.",
      workflow: wf.name,
      version: wf.version,
      input: {},
      followUp: "Open the execution to inspect its event log and live status.",
    });
    covered.add(key);
  }

  return presets;
}
