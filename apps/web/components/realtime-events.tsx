"use client";

import { useEventStream } from "@/hooks/use-event-stream";

/** Mounts the real-time SSE subscription for the whole app. */
export function RealtimeEvents() {
  useEventStream();
  return null;
}
