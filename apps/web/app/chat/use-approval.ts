"use client";

import { useState } from "react";

export type ApprovalStatus = "idle" | "working" | "done" | "declined";

export function useApproval(delay = 1000) {
  const [status, setStatus] = useState<ApprovalStatus>("idle");

  const approve = () => {
    if (status !== "idle") return;
    setStatus("working");
    setTimeout(() => setStatus("done"), delay);
  };

  const decline = () => {
    if (status !== "idle") return;
    setStatus("declined");
  };

  return { status, approve, decline };
}
