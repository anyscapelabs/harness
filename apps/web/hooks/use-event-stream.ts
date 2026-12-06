"use client";

import { useAuth } from "@clerk/react";
import { useQueryClient } from "@tanstack/react-query";
import { useEffect } from "react";

const EVENT_TYPES = [
  "watcher.updated",
  "watcher.event",
  "chat.message",
  "chat.updated",
  "inbox.updated",
  "job.updated",
  "integration.updated",
  "routine.updated",
  "resync",
] as const;

const TOPIC_KEYS: Record<string, string[]> = {
  watchers: ["watchers"],
  chat: ["chat", "state"],
  inbox: ["inbox"],
  jobs: ["chat", "state"],
  integrations: ["chat", "state"],
  routines: ["routines"],
};

function invalidateFor(queryClient: ReturnType<typeof useQueryClient>, topic?: string) {
  const key = topic ? TOPIC_KEYS[topic] : undefined;
  if (key) {
    void queryClient.invalidateQueries({ queryKey: key });
    if (topic === "watchers") void queryClient.invalidateQueries({ queryKey: ["watchers"] });
    if (topic === "integrations") void queryClient.invalidateQueries({ queryKey: ["watchers"] });
  } else {
    void queryClient.invalidateQueries();
  }
}

/**
 * Real-time SSE subscription. Connects to /v1/events/stream and invalidates
 * React Query caches immediately on every event so the UI updates without a
 * manual refresh. Events are hints; authoritative state is re-fetched.
 * Reconnects with a fresh auth token; a resync event reloads everything.
 */
export function useEventStream(enabled = true) {
  const { isLoaded, isSignedIn, getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  useEffect(() => {
    if (!enabled || !isLoaded || !isSignedIn) return;
    const baseUrl = process.env.NEXT_PUBLIC_API_URL;
    if (!baseUrl) return;

    let cancelled = false;
    let source: EventSource | null = null;
    let reconnectTimer: ReturnType<typeof setTimeout> | null = null;
    let attempt = 0;

    const onEvent = (evt: MessageEvent) => {
      let topic: string | undefined;
      try {
        const parsed = JSON.parse(evt.data) as { topic?: string; type?: string };
        topic = parsed.topic;
        if (parsed.type === "resync") {
          void queryClient.invalidateQueries();
          return;
        }
      } catch {
        // ignore malformed payloads; still invalidate below
      }
      invalidateFor(queryClient, topic);
    };

    const connect = async () => {
      if (cancelled) return;
      let token: string | null = null;
      try {
        token = await getToken();
      } catch {
        token = null;
      }
      if (cancelled) return;
      const url = `${baseUrl}/v1/events/stream?access_token=${encodeURIComponent(token ?? "")}`;
      const es = new EventSource(url);
      source = es;
      for (const type of EVENT_TYPES) {
        es.addEventListener(type, onEvent as EventListener);
      }
      es.onmessage = onEvent;
      es.onopen = () => {
        attempt = 0;
        // Sync anything missed while disconnected.
        void queryClient.invalidateQueries();
      };
      es.onerror = () => {
        es.close();
        if (source === es) source = null;
        if (cancelled) return;
        attempt += 1;
        const delay = Math.min(1000 * 2 ** attempt, 15000);
        reconnectTimer = setTimeout(() => void connect(), delay);
      };
    };

    void connect();

    return () => {
      cancelled = true;
      if (reconnectTimer) clearTimeout(reconnectTimer);
      source?.close();
      source = null;
    };
  }, [enabled, isLoaded, isSignedIn, getToken, queryClient]);
}
