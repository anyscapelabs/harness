"use client";

import { AnimatePresence, motion, useReducedMotion } from "framer-motion";
import { useEffect, useMemo, useState } from "react";

const FALLBACK_STEPS = ["Thinking..."];

export function ThinkingIndicator({
  activity,
  className = "",
}: {
  activity?: string | null;
  className?: string;
}) {
  const reduceMotion = useReducedMotion();
  const liveActivity = activity?.trim() || "";
  const steps = useMemo(
    () => (liveActivity ? [liveActivity] : FALLBACK_STEPS),
    [liveActivity],
  );
  const [index, setIndex] = useState(0);

  useEffect(() => {
    if (liveActivity) {
      return;
    }
    const timer = window.setInterval(() => {
      setIndex((current) => (current + 1) % FALLBACK_STEPS.length);
    }, 2400);
    return () => window.clearInterval(timer);
  }, [liveActivity]);

  const label = steps[index % steps.length] ?? steps[0];

  return (
    <motion.div
      layout
      initial={reduceMotion ? false : { opacity: 0, y: 8, scale: 0.97 }}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      exit={{ opacity: 0, y: -4, scale: 0.98 }}
      transition={{ duration: 0.3, ease: "easeOut" }}
      role="status"
      aria-live="polite"
      aria-label="Argus is thinking"
      className={`relative flex w-fit items-center gap-2.5 overflow-hidden rounded-full border border-[var(--bg-quaternary)] bg-tertiary px-3.5 py-2 text-sm text-secondary shadow-sm ${className}`}
    >
      <motion.span
        aria-hidden
        className="pointer-events-none absolute inset-y-0 w-1/3 bg-gradient-to-r from-transparent via-accent-primary/10 to-transparent"
        animate={reduceMotion ? undefined : { x: ["-120%", "320%"] }}
        transition={{ duration: 2.6, repeat: Infinity, ease: "linear" }}
      />

      <span className="relative flex h-4 w-4 shrink-0 items-center justify-center">
        <motion.span
          className="absolute inset-0 rounded-full border border-accent-primary/40"
          animate={
            reduceMotion
              ? undefined
              : { scale: [0.7, 1.15], opacity: [0.7, 0] }
          }
          transition={{
            duration: 1.8,
            repeat: Infinity,
            ease: "easeOut",
          }}
        />
        <motion.span
          className="absolute inset-0 rounded-full border border-accent-primary/40"
          animate={
            reduceMotion
              ? undefined
              : { scale: [0.7, 1.15], opacity: [0.7, 0] }
          }
          transition={{
            duration: 1.8,
            repeat: Infinity,
            ease: "easeOut",
            delay: 0.9,
          }}
        />
        <span className="relative h-1.5 w-1.5 rounded-full bg-accent-primary" />
      </span>

      <span className="relative block h-5 overflow-hidden">
        <AnimatePresence mode="wait" initial={false}>
          <motion.span
            key={label}
            initial={reduceMotion ? false : { opacity: 0, y: 8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={reduceMotion ? undefined : { opacity: 0, y: -8 }}
            transition={{ duration: 0.24, ease: "easeOut" }}
            className="block whitespace-nowrap bg-gradient-to-r from-[var(--text-secondary)] via-[var(--text-primary)] to-[var(--text-secondary)] bg-[length:200%_100%] bg-clip-text font-medium text-transparent [animation:thinking-shimmer_2.8s_linear_infinite]"
          >
            {label}
          </motion.span>
        </AnimatePresence>
      </span>
    </motion.div>
  );
}
