"use client";

import { useEffect, useRef, useState } from "react";
import type { ExecutionEvent } from "./types";

export type StreamState = "connecting" | "live" | "ended" | "offline";

export interface StreamHandlers {
  // onEvent receives each new event; callers usually append it to a cache.
  onEvent?: (event: ExecutionEvent) => void;
  // onEnd fires once the execution is terminal and the stream closes.
  onEnd?: () => void;
}

// Streams through the dashboard BFF so the session cookie stays first-party.
const STREAM_BASE = "/api/relay";

// useExecutionStream subscribes to an execution's SSE stream and reports
// the connection state for the UI indicator.
export function useExecutionStream(executionId: string, handlers: StreamHandlers): StreamState {
  const [state, setState] = useState<StreamState>("connecting");

  // Keep handlers in a ref so an inline callback does not resubscribe.
  const handlersRef = useRef(handlers);
  useEffect(() => {
    handlersRef.current = handlers;
  });

  useEffect(() => {
    const source = new EventSource(`${STREAM_BASE}/executions/${executionId}/stream`);
    setState("connecting");

    source.onopen = () => setState("live");
    source.addEventListener("event", (message) => {
      setState("live");
      const event = JSON.parse((message as MessageEvent).data) as ExecutionEvent;
      handlersRef.current.onEvent?.(event);
    });
    source.addEventListener("end", () => {
      setState("ended");
      source.close();
      handlersRef.current.onEnd?.();
    });
    source.onerror = () => {
      // EventSource reconnects on its own; report it until it reopens.
      setState("offline");
    };

    return () => source.close();
  }, [executionId]);

  return state;
}
