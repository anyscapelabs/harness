"use client";

import { useEffect, useRef } from "react";
import { IoCallOutline } from "react-icons/io5";

import { useToast } from "@/components/toast";

export type CallData = {
  status?: "queued" | "ringing" | "in_progress" | "completed" | "failed";
  reason?: string;
  urgency?: string;
  message?: string;
  sid?: string;
  error?: string;
};

export function CallCard({ data }: { data: CallData }) {
  const { showToast } = useToast();
  const errorRef = useRef<string | null>(null);
  const failed = data.status === "failed";

  useEffect(() => {
    if (!data.error) {
      errorRef.current = null;
      return;
    }
    if (errorRef.current === data.error) {
      return;
    }
    errorRef.current = data.error;
    showToast(data.error);
  }, [data.error, showToast]);
  const label =
    data.status === "completed"
      ? "Call completed"
      : data.status === "in_progress" || data.status === "ringing"
        ? "Call in progress"
        : failed
          ? "Call failed"
          : "Calling you";

  return (
    <div className="w-full max-w-md rounded-2xl bg-secondary p-4">
      <div className="flex items-start gap-3">
        <span className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-full ${failed ? "bg-accent-danger/15 text-accent-danger" : "bg-accent-blue/15 text-accent-blue"}`}>
          <IoCallOutline size={18} />
        </span>
        <div className="min-w-0">
          <p className="text-sm font-medium text-primary">{label}</p>
          {data.reason && (
            <p className="mt-0.5 text-xs text-secondary">{data.reason}</p>
          )}
          {data.message && (
            <p className="mt-2 whitespace-pre-wrap text-sm leading-6 text-secondary">
              {data.message}
            </p>
          )}
          {data.urgency && data.urgency !== "normal" && (
            <span className="mt-2 inline-block rounded-full bg-accent-yellow/15 px-2 py-0.5 text-[11px] font-medium text-accent-yellow">
              {data.urgency}
            </span>
          )}
        </div>
      </div>
    </div>
  );
}
