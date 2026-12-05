"use client";

import { motion } from "framer-motion";
import { IoCheckmark } from "react-icons/io5";
import type { ApprovalStatus } from "./use-approval";

function Spinner() {
  return (
    <span className="h-3 w-3 animate-spin rounded-full border-2 border-current border-t-transparent" />
  );
}

function Tick() {
  return (
    <motion.span
      initial={{ scale: 0.5, opacity: 0 }}
      animate={{ scale: 1, opacity: 1 }}
      transition={{ type: "spring", stiffness: 320, damping: 22 }}
      className="flex items-center justify-center"
    >
      <IoCheckmark size={16} />
    </motion.span>
  );
}

export function ApprovalActions({
  status,
  onApprove,
  onDecline,
  confirmLabel = "Approve",
  cancelLabel = "Decline",
}: {
  status: ApprovalStatus;
  onApprove: () => void;
  onDecline: () => void;
  confirmLabel?: string;
  cancelLabel?: string;
}) {
  if (status === "declined") {
    return (
      <p className="mt-4 text-right text-xs font-medium text-secondary">
        Declined
      </p>
    );
  }

  return (
    <div className="mt-4 flex items-center justify-end gap-2">
      <button
        type="button"
        onClick={onDecline}
        disabled={status !== "idle"}
        className="cursor-pointer rounded-full bg-tertiary px-3 py-1.5 text-xs font-medium text-primary transition-colors hover:bg-quaternary disabled:cursor-default disabled:opacity-60"
      >
        {cancelLabel}
      </button>
      <button
        type="button"
        onClick={onApprove}
        disabled={status !== "idle"}
        className={`inline-flex min-w-14 cursor-pointer items-center justify-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors disabled:cursor-default ${
          status === "done"
            ? "bg-tertiary text-accent-green"
            : "bg-foreground text-background hover:opacity-90 disabled:opacity-70"
        }`}
      >
        {status === "done" ? (
          <Tick />
        ) : status === "working" ? (
          <>
            <Spinner />
            {confirmLabel}
          </>
        ) : (
          confirmLabel
        )}
      </button>
    </div>
  );
}
