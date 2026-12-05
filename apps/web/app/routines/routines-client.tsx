"use client";

import {
  IoPauseOutline,
  IoPlayOutline,
  IoRefreshOutline,
  IoTrashOutline,
} from "react-icons/io5";

import { IosSpinner } from "@/components/ios-spinner";
import { useToast } from "@/components/toast";
import {
  useDeleteRoutine,
  useRoutines,
  useRunRoutine,
  useSetRoutineStatus,
} from "@/hooks/use-routines";

function formatNext(iso: string): string {
  if (!iso) {
    return "Not scheduled";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "Not scheduled";
  }
  return date.toLocaleString([], {
    weekday: "short",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export default function RoutinesClient() {
  const routines = useRoutines();
  const setStatus = useSetRoutineStatus();
  const runRoutine = useRunRoutine();
  const deleteRoutine = useDeleteRoutine();
  const { showToast } = useToast();
  const items = routines.data?.routines ?? [];
  const busy =
    setStatus.isPending || runRoutine.isPending || deleteRoutine.isPending;

  const act = async (fn: () => Promise<unknown>) => {
    try {
      await fn();
    } catch (err) {
      showToast(err instanceof Error ? err.message : "Unable to update routine.");
    }
  };

  return (
    <main
      tabIndex={0}
      className="flex min-h-0 flex-1 flex-col overflow-y-auto outline-none [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <div className="flex min-h-full w-full flex-col">
        <div className="sticky top-0 z-10">
          <div className="relative">
            <div className="pointer-events-none absolute inset-0 bg-primary/40 backdrop-blur-md [mask-image:linear-gradient(to_bottom,black_35%,transparent)]" />
            <header className="relative mx-auto flex w-full max-w-lg flex-col gap-1 px-4 pt-6 pb-4">
              <h1 className="text-2xl font-medium text-primary">
                Scheduled Routines
              </h1>
            </header>
          </div>
        </div>

        <div className="mx-auto w-full max-w-lg px-4 pb-6">
          {routines.isLoading ? (
            <div className="flex items-center justify-center py-16">
              <IosSpinner size={22} className="text-subtle" />
            </div>
          ) : routines.isError ? (
            <div className="flex items-center justify-center gap-2 py-16 text-sm text-secondary">
              Unable to load routines.
              <button
                type="button"
                onClick={() => routines.refetch()}
                className="cursor-pointer underline underline-offset-2"
              >
                Retry
              </button>
            </div>
          ) : items.length === 0 ? (
            <p className="mx-auto max-w-xl py-12 text-center text-sm text-subtle">
              No routines yet. Tell Argus what should happen repeatedly.
            </p>
          ) : (
            <ul className="mt-2 flex flex-col gap-3">
              {items.map((routine) => (
                <li
                  key={routine.id}
                  className="mx-auto flex w-full max-w-lg items-start gap-4 rounded-2xl bg-secondary px-3 py-3"
                >
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <h2 className="text-sm font-medium text-primary">
                        {routine.title}
                      </h2>
                      <span
                        className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                          routine.status === "active"
                            ? "bg-accent-green/15 text-accent-green"
                            : "bg-tertiary text-subtle"
                        }`}
                      >
                        {routine.status === "active" ? "Active" : "Paused"}
                      </span>
                    </div>
                    <p className="mt-1 text-sm leading-relaxed text-tertiary">
                      {routine.schedule || routine.cron}
                    </p>
                    <p className="mt-1 line-clamp-2 text-xs leading-relaxed text-subtle">
                      {routine.instructions}
                    </p>
                    <p className="mt-1 text-xs text-subtle">
                      Next: {formatNext(routine.next_run_at)}
                      {routine.last_run_at
                        ? ` · Last: ${formatNext(routine.last_run_at)}`
                        : ""}
                    </p>
                  </div>
                  <div className="flex shrink-0 items-center gap-1">
                    <button
                      type="button"
                      aria-label={`Run ${routine.title} now`}
                      title="Run now"
                      onClick={() => void act(() => runRoutine.mutateAsync({ id: routine.id }))}
                      disabled={busy}
                      className="cursor-pointer rounded-full p-1.5 text-subtle transition-colors hover:text-primary disabled:cursor-default disabled:opacity-50"
                    >
                      <IoRefreshOutline size={16} />
                    </button>
                    <button
                      type="button"
                      aria-label={
                        routine.status === "active"
                          ? `Pause ${routine.title}`
                          : `Resume ${routine.title}`
                      }
                      title={routine.status === "active" ? "Pause" : "Resume"}
                      onClick={() =>
                        void act(() =>
                          setStatus.mutateAsync({
                            id: routine.id,
                            status: routine.status === "active" ? "paused" : "active",
                          }),
                        )
                      }
                      disabled={busy}
                      className="cursor-pointer rounded-full p-1.5 text-subtle transition-colors hover:text-primary disabled:cursor-default disabled:opacity-50"
                    >
                      {routine.status === "active" ? (
                        <IoPauseOutline size={16} />
                      ) : (
                        <IoPlayOutline size={16} />
                      )}
                    </button>
                    <button
                      type="button"
                      aria-label={`Delete ${routine.title}`}
                      title="Delete"
                      onClick={() => void act(() => deleteRoutine.mutateAsync({ id: routine.id }))}
                      disabled={busy}
                      className="cursor-pointer rounded-full p-1.5 text-subtle transition-colors hover:text-primary disabled:cursor-default disabled:opacity-50"
                    >
                      <IoTrashOutline size={16} />
                    </button>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>
    </main>
  );
}
