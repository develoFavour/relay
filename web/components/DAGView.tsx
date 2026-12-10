"use client";

import { useMemo } from "react";
import {
  Background,
  BackgroundVariant,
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

const NODE_WIDTH = 220;
const COLUMN_GAP = 64;

type StepNodeData = {
  label: string;
  kind: string;
  state: string;
  compensation: boolean;
};

type StepNode = Node<StepNodeData, "step">;

const STATE_STYLES: Record<string, string> = {
  running: "border-obsidian bg-snow text-obsidian",
  waiting: "border-iron bg-snow text-obsidian",
  completed: "border-cloud bg-snow text-obsidian",
  failed: "border-ember bg-snow text-obsidian",
  compensated: "border-ember bg-snow text-obsidian",
};

const STATE_BADGES: Record<string, string> = {
  running: "bg-graphite text-snow",
  waiting: "bg-iron text-snow",
  completed: "border border-cloud bg-[#fafafa] text-steel",
  failed: "bg-ember text-snow",
  compensated: "bg-ember text-snow",
};

const KIND_ICONS: Record<string, string> = {
  workflow: "◆",
  activity: "▣",
  timer: "◷",
  signal: "◈",
};

function StepNodeView({ data }: NodeProps<StepNode>) {
  const style = STATE_STYLES[data.state] ?? "border-cloud bg-snow text-obsidian";
  const badge = STATE_BADGES[data.state] ?? "border border-cloud bg-[#fafafa] text-steel";

  return (
    <div
      className={`relative w-[220px] rounded-[14px] border px-4 py-3 ${
        data.compensation ? "border-dashed" : ""
      } ${style}`}
    >
      <Handle type="target" position={Position.Left} className="!h-2 !w-2 !border-0 !bg-mist" />
      <div className="flex items-center justify-between gap-2">
        <span className="flex items-center gap-1.5 text-[12px] text-fog">
          <span>{KIND_ICONS[data.kind] ?? "•"}</span>
          <span className="capitalize">{data.compensation ? `${data.kind} · undo` : data.kind}</span>
        </span>
        <span className={`rounded-[12px] px-2 py-0.5 text-[11px] font-medium capitalize ${badge}`}>
          {data.state}
        </span>
      </div>
      <div className="mt-2 truncate text-[14px] font-semibold text-obsidian" title={data.label}>
        {data.label}
      </div>
      <Handle type="source" position={Position.Right} className="!h-2 !w-2 !border-0 !bg-mist" />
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
    const color = compensation ? "#ff5a00" : "#a1a1aa";
    edges.push({
      id: `${from}->${to}`,
      source: from,
      target: to,
      animated: compensation,
      style: compensation ? { stroke: color, strokeDasharray: "6 4" } : { stroke: color },
      markerEnd: { type: MarkerType.ArrowClosed, color },
    });
  };

  for (const step of steps) {
    const node: StepNode = {
      id: step.id,
      type: "step",
      position: step.compensation
        ? { x: compensationIndex * (NODE_WIDTH + COLUMN_GAP), y: 150 }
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
      <div className="flex h-full items-center justify-center bg-[#fafafa] text-[14px] text-fog">
        No steps recorded yet.
      </div>
    );
  }

  return (
    <ReactFlow
      nodes={nodes}
      edges={edges}
      nodeTypes={nodeTypes}
      fitView
      fitViewOptions={{ padding: 0.28 }}
      nodesDraggable={false}
      nodesConnectable={false}
      edgesFocusable={false}
      minZoom={0.3}
      proOptions={{ hideAttribution: false }}
    >
      <Background variant={BackgroundVariant.Dots} color="#d4d4d8" gap={20} size={1} />
      <Controls showInteractive={false} />
    </ReactFlow>
  );
}
