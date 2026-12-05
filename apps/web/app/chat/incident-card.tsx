"use client";

import { useEffect, useState } from "react";

export type IncidentData = {
  title: string;
  severity?: "low" | "medium" | "high" | "critical";
  summary: string;
  customerMessage: string;
  escalationSeconds?: number;
  callStatus: "connected" | "ringing" | "escalated" | "ended" | "no_answer";
  details?: { label: string; value: string }[];
};

const SEVERITY = {
  low: { label: "Low", className: "bg-tertiary text-secondary" },
  medium: {
    label: "Medium",
    className: "bg-accent-yellow/15 text-accent-yellow",
  },
  high: { label: "High", className: "bg-accent-danger/15 text-accent-danger" },
  critical: {
    label: "Critical",
    className: "bg-accent-danger/15 text-accent-danger",
  },
} as const;

const CALL = {
  connected: { label: "Connected", dot: "bg-accent-green" },
  ringing: { label: "Ringing", dot: "bg-accent-yellow" },
  escalated: { label: "Escalated", dot: "bg-accent-danger" },
  ended: { label: "Ended", dot: "bg-[var(--text-subtle)]" },
  no_answer: { label: "No answer", dot: "bg-accent-danger" },
} as const;

export function IncidentCard({ data }: { data: IncidentData }) {
  const [secondsLeft, setSecondsLeft] = useState(data.escalationSeconds ?? 0);

  useEffect(() => {
    if (data.escalationSeconds === undefined) return;
    const id = setInterval(() => {
      setSecondsLeft((current) => (current > 0 ? current - 1 : 0));
    }, 1000);
    return () => clearInterval(id);
  }, [data.escalationSeconds]);

  const minutes = Math.floor(secondsLeft / 60);
  const seconds = secondsLeft % 60;
  const timer = `${String(minutes).padStart(2, "0")}:${String(seconds).padStart(2, "0")}`;
  const severity = SEVERITY[data.severity ?? "medium"];
  const call = CALL[data.callStatus];

  return (
    <div className="w-full max-w-md rounded-2xl bg-secondary p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-xs font-medium text-secondary">Incident</p>
          <p className="text-sm font-medium text-primary">{data.title}</p>
        </div>
        <span
          className={`shrink-0 rounded-full px-2 py-0.5 text-[11px] font-medium ${severity.className}`}
        >
          {severity.label}
        </span>
      </div>

      <p className="mt-3 text-sm leading-6 text-secondary">{data.summary}</p>

      <div className="mt-3 border-l-2 border-[var(--bg-quaternary)] pl-3">
        <p className="text-xs font-medium text-secondary">Told the customer</p>
        <p className="mt-1 text-sm leading-6 text-secondary">
          {data.customerMessage}
        </p>
      </div>

      <div className="mt-3 flex flex-col divide-y divide-[var(--bg-quaternary)]">
        <div className="flex items-center justify-between gap-3 py-2">
          <span className="text-xs text-secondary">Escalation</span>
          <span className="font-mono text-xs font-medium tabular-nums text-primary">
            {secondsLeft > 0 ? timer : "Escalated"}
          </span>
        </div>
        <div className="flex items-center justify-between gap-3 py-2">
          <span className="text-xs text-secondary">Call</span>
          <span className="flex items-center gap-1.5 text-xs font-medium text-primary">
            <span className={`h-1.5 w-1.5 rounded-full ${call.dot}`} />
            {call.label}
          </span>
        </div>
        {data.details?.map((detail, index) => (
          <div
            key={`${detail.label}-${index}`}
            className="flex items-center justify-between gap-3 py-2"
          >
            <span className="shrink-0 text-xs text-secondary">
              {detail.label}
            </span>
            <span className="truncate text-xs font-medium text-primary">
              {detail.value}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}
