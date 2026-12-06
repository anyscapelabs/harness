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
      initial={reduceMotion ? false : { opacity: 0, y: 6 }}
      animate={{ opacity: 1, y: 0 }}
      exit={reduceMotion ? undefined : { opacity: 0, y: -4 }}
      transition={{ duration: 0.3, ease: "easeOut" }}
      role="status"
      aria-live="polite"
      aria-label="Argus is thinking"
      className={`relative w-fit text-sm ${className}`}
    >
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
