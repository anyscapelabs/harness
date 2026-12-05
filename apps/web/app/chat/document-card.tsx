"use client";

import { ApprovalActions } from "./approval-actions";
import { useApproval } from "./use-approval";

export type DocumentKind =
  | "quotation"
  | "invoice"
  | "receipt"
  | "payment_proof"
  | "bill";

export type DocumentData = {
  kind: DocumentKind;
  number: string;
  pdf_url?: string;
  source?: string;
  meta?: { label: string; value: string }[];
  items?: { description: string; amount: string }[];
  subtotal?: string;
  tax?: string;
  total: string;
  totalLabel?: string;
  note?: string;
  prompt?: string;
  confirmLabel?: string;
  cancelLabel?: string;
};

const LABELS: Record<DocumentKind, string> = {
  quotation: "Quotation",
  invoice: "Invoice",
  receipt: "Receipt",
  payment_proof: "Payment proof",
  bill: "Bill",
};

const CONFIRM_LABELS: Record<DocumentKind, string> = {
  quotation: "Send quote",
  invoice: "Send invoice",
  receipt: "Send receipt",
  payment_proof: "Send receipt",
  bill: "Pay",
};

export function DocumentCard({ data }: { data: DocumentData }) {
  const { status, approve, decline } = useApproval();

  return (
    <div className="w-full max-w-md rounded-2xl bg-secondary p-4">
      <div className="min-w-0">
        <p className="text-xs font-medium text-secondary">{LABELS[data.kind]}</p>
        <p className="text-sm font-medium text-primary">{data.number}</p>
      </div>

      {data.source && (
        <p className="mt-3 text-xs text-secondary">
          Received via{" "}
          <span className="font-medium text-primary">{data.source}</span>
        </p>
      )}

      {data.meta && data.meta.length > 0 && (
        <div className="mt-3 flex flex-col divide-y divide-[var(--bg-quaternary)]">
          {data.meta.map((row, index) => (
            <div
              key={`${row.label}-${index}`}
              className="flex items-center justify-between gap-3 py-2"
            >
              <span className="shrink-0 text-xs text-secondary">
                {row.label}
              </span>
              <span className="truncate text-xs font-medium text-primary">
                {row.value}
              </span>
            </div>
          ))}
        </div>
      )}

      {data.items && data.items.length > 0 && (
        <div className="mt-3 flex flex-col divide-y divide-[var(--bg-quaternary)]">
          {data.items.map((item, index) => (
            <div
              key={`${item.description}-${index}`}
              className="flex items-center justify-between gap-3 py-2"
            >
              <span className="truncate text-xs text-secondary">
                {item.description}
              </span>
              <span className="shrink-0 text-xs font-medium text-primary">
                {item.amount}
              </span>
            </div>
          ))}
        </div>
      )}

      <div className="mt-3 flex flex-col gap-1 border-t border-[var(--bg-quaternary)] pt-3">
        {data.subtotal && (
          <div className="flex items-center justify-between gap-3">
            <span className="text-xs text-secondary">Subtotal</span>
            <span className="text-xs text-primary">{data.subtotal}</span>
          </div>
        )}
        {data.tax && (
          <div className="flex items-center justify-between gap-3">
            <span className="text-xs text-secondary">Tax</span>
            <span className="text-xs text-primary">{data.tax}</span>
          </div>
        )}
        <div className="flex items-center justify-between gap-3">
          <span className="text-sm font-medium text-secondary">
            {data.totalLabel ?? "Total"}
          </span>
          <span className="text-sm font-semibold text-primary">
            {data.total}
          </span>
        </div>
      </div>

      {data.note && <p className="mt-3 text-xs text-secondary">{data.note}</p>}

      {data.prompt && (
        <p className="mt-4 text-xs text-secondary">{data.prompt}</p>
      )}

      {data.pdf_url && (
        <div className="mt-3">
          <a
            href={data.pdf_url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center rounded-full bg-tertiary px-3 py-1.5 text-xs font-medium text-primary transition-opacity hover:opacity-80"
          >
            Open PDF
          </a>
        </div>
      )}

      {data.kind === "bill" ? (
        <div className="mt-4 flex items-center justify-end">
          <button
            type="button"
            disabled
            className="cursor-default rounded-full bg-tertiary px-3 py-1.5 text-xs font-medium text-secondary opacity-60"
          >
            Pay
          </button>
        </div>
      ) : (
        <ApprovalActions
          status={status}
          onApprove={approve}
          onDecline={decline}
          confirmLabel={data.confirmLabel ?? CONFIRM_LABELS[data.kind]}
          cancelLabel={data.cancelLabel}
        />
      )}
    </div>
  );
}
