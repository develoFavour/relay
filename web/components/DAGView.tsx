"use client";

import { useMemo } from "react";
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  type Edge,
  type Node,
  type NodeProps,
} from "@xyflow/react";
import "@xyflow/react/dist/style.css";
import type { Step } from "@/lib/derive";

const NODE_WIDTH = 210;
const COLUMN_GAP = 70;

type StepNodeData = {
  label: string;
  kind: string;
  state: string;
  compensation: boolean;
};

type StepNode = Node<StepNodeData, "step">;

const STATE_STYLES: Record<string, string> = {
  running: "border-sky-400/60 bg-sky-500/10 text-sky-100",
  waiting: "border-amber-400/60 bg-amber-500/10 text-amber-100",
  completed: "border-emerald-400/50 bg-emerald-500/10 text-emerald-100",
  failed: "border-rose-400/60 bg-rose-500/10 text-rose-100",
  compensated: "border-orange-400/60 bg-orange-500/10 text-orange-100",
};

const KIND_ICONS: Record<string, string> = {
  workflow: "◆",
  activity: "▣",
  timer: "◷",
  signal: "◈",
};

function StepNodeView({ data }: NodeProps<StepNode>) {
  const style = STATE_STYLES[data.state] ?? "border-white/15 bg-white/5 text-zinc-200";
  return (
    <div
      className={`relative w-[210px] rounded-xl border px-3 py-2 shadow-lg backdrop-blur ${
        data.compensation ? "border-dashed" : ""
      } ${style}`}
    >
      <Handle type="target" position={Position.Left} className="!h-2 !w-2 !border-0 !bg-slate-500" />
      <div className="flex items-center gap-2 text-[10px] uppercase tracking-wider opacity-70">
        <span>{KIND_ICONS[data.kind] ?? "•"}</span>
        <span>{data.compensation ? `${data.kind} · undo` : data.kind}</span>
      </div>
      <div className="mt-1 truncate text-sm font-semibold" title={data.label}>
        {data.label}
      </div>
      <div className="mt-0.5 text-[10px] uppercase tracking-wider opacity-60">{data.state}</div>
      <Handle type="source" position={Position.Right} className="!h-2 !w-2 !border-0 !bg-slate-500" />
    </div>
  );
}

const nodeTypes = { step: StepNodeView };

function buildGraph(steps: Step[]): { nodes: StepNode[]; edges: Edge[] } {
  const nodes: StepNode[] = [];
  const edges: Edge[] = [];

  let mainIndex = 0;
  let compensationIndex = 0;
  let prevMain: string | null = null;
  let prevCompensation: string | null = null;

  const connect = (from: string, to: string, compensation: boolean) => {
    const color = compensation ? "#fb7185" : "#64748b";
    edges.push({
      id: `${from}->${to}`,
      source: from,
      target: to,
      animated: compensation,
      style: compensation
        ? { stroke: color, strokeDasharray: "6 4" }
        : { stroke: color },
      markerEnd: { type: MarkerType.ArrowClosed, color },
    });
  };

  for (const step of steps) {
    const node: StepNode = {
      id: step.id,
      type: "step",
      position: step.compensation
        ? { x: compensationIndex * (NODE_WIDTH + COLUMN_GAP), y: 170 }
        : { x: mainIndex * (NODE_WIDTH + COLUMN_GAP), y: 0 },
      data: {
        label: step.name,
        kind: step.kind,
        state: step.state,
        compensation: step.compensation,
      },
      draggable: false,
    };
    nodes.push(node);

    if (step.compensation) {
      if (prevCompensation) {
        connect(prevCompensation, node.id, true);
      } else if (prevMain) {
        connect(prevMain, node.id, true);
      }
      prevCompensation = node.id;
      compensationIndex++;
    } else {
      if (prevMain) connect(prevMain, node.id, false);
      prevMain = node.id;
      mainIndex++;
    }
  }

  return { nodes, edges };
}

export function DAGView({ steps }: { steps: Step[] }) {
  const { nodes, edges } = useMemo(() => buildGraph(steps), [steps]);

  if (steps.length === 0) {
    return (
      <div className="flex h-full items-center justify-center text-sm text-zinc-500">
        No steps yet.
      </div>
    );
  }

  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      fitView
      fitViewOptions={{ padding: 0.25 }}
      nodesDraggable={false}
      nodesConnectable={false}
      edgesFocusable={false}
      minZoom={0.3}
      proOptions={{ hideAttribution: false }}
    >
      <Background color="#1e293b" gap={24} />
      <Controls showInteractive={false} />
    </ReactFlow>
  );
}
