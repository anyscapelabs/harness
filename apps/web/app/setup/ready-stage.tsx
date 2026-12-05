"use client";

import { useEffect, useRef, useState } from "react";
import { AnimatePresence, motion } from "framer-motion";
import { useRouter } from "next/navigation";
import { useOnboardingComplete } from "@/hooks/use-onboarding";

const LINES = [
  <span key="ready">
    <span className="font-mono">Argus Harness</span> is getting ready
  </span>,
  <span key="abilities">
    It can <span className="font-mono">see</span>,{" "}
    <span className="font-mono">record</span>,{" "}
    <span className="font-mono">act</span>
  </span>,
  <span key="urgent">
    When it&apos;s urgent, it knows how to{" "}
    <span className="font-mono">reach out</span>, so you never lose important
    calls or customers
  </span>,
];

export function ReadyStage({ flow }: { flow: string }) {
  const router = useRouter();
  const { mutateAsync } = useOnboardingComplete();
  const completed = useRef(false);
  const [index, setIndex] = useState(0);
  const [leaving, setLeaving] = useState(false);
  const [nextPath, setNextPath] = useState("/chat");

  useEffect(() => {
    if (!flow || completed.current) {
      return;
    }
    completed.current = true;
    mutateAsync(flow)
      .then((result) => setNextPath(result.next_path))
      .catch(() => null);
  }, [flow, mutateAsync]);

  useEffect(() => {
    if (index >= LINES.length) {
      const timeout = window.setTimeout(() => router.push(nextPath), 600);
      return () => window.clearTimeout(timeout);
    }

    const timeout = window.setTimeout(() => {
      if (index === LINES.length - 1) {
        setLeaving(true);
      }
      setIndex((current) => current + 1);
    }, index === LINES.length - 1 ? 2600 : 1800);

    return () => window.clearTimeout(timeout);
  }, [index, nextPath, router]);

  return (
    <motion.main
      animate={{ opacity: leaving ? 0 : 1, scale: leaving ? 0.98 : 1 }}
      transition={{ duration: 0.5, ease: "easeInOut" }}
      className="flex min-h-screen items-center justify-center bg-primary px-6"
    >
      <AnimatePresence mode="wait" initial={false}>
        {index < LINES.length && (
          <motion.p
            key={index}
            aria-live="polite"
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -12 }}
            transition={{ duration: 0.45, ease: "easeInOut" }}
            className="max-w-xl text-center text-3xl text-primary"
          >
            {LINES[index]}
          </motion.p>
        )}
      </AnimatePresence>
    </motion.main>
  );
}
