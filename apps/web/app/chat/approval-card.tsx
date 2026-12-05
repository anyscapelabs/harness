"use client";

import { ApprovalActions } from "./approval-actions";
import { useApproval } from "./use-approval";

export type ApprovalData = {
  approval_id?: string;
  title: string;
  description?: string;
  amount?: string;
  preview?: string;
  details?: { label: string; value: string }[];
  confirmLabel?: string;
  cancelLabel?: string;
  status?: "pending" | "approved" | "declined";
};

export function ApprovalCard({
  data,
  onApprove,
  onDecline,
}: {
  data: ApprovalData;
  onApprove?: () => void;
  onDecline?: () => void;
}) {
  const local = useApproval();
  const status =
    data.status === "approved"
      ? "done"
      : data.status === "declined"
        ? "declined"
        : local.status;
  const approve = onApprove ?? local.approve;
  const decline = onDecline ?? local.decline;

  return (
    <div className="w-full max-w-md rounded-2xl bg-secondary p-4">
      <div className="min-w-0">
        <p className="text-sm font-medium text-primary">{data.title}</p>
        {data.description && (
          <p className="mt-0.5 text-xs text-secondary">{data.description}</p>
        )}
      </div>

      {data.amount && (
        <p className="mt-3 text-2xl font-semibold tracking-tight text-primary">
          {data.amount}
        </p>
      )}

      {data.preview && (
        <p className="mt-3 whitespace-pre-wrap border-l-2 border-[var(--bg-quaternary)] pl-3 text-sm leading-6 text-secondary">
          {data.preview}
        </p>
      )}

      {data.details && data.details.length > 0 && (
        <div className="mt-3 flex flex-col divide-y divide-[var(--bg-quaternary)]">
          {data.details.map((detail, index) => (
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
      )}

      <ApprovalActions
        status={status}
        onApprove={approve}
        onDecline={decline}
        confirmLabel={data.confirmLabel}
        cancelLabel={data.cancelLabel}
      />
    </div>
  );
}
