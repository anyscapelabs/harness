"use client";

import { motion } from "framer-motion";
import type { ReactNode } from "react";

export function MessageBubble({
  role,
  time,
  animate = true,
  children,
}: {
  role: "agent" | "user";
  time?: string;
  animate?: boolean;
  children: ReactNode;
}) {
  const isUser = role === "user";

  return (
    <motion.div
      initial={animate ? { opacity: 0, y: 10, scale: 0.98 } : false}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      transition={{ duration: 0.28, ease: "easeOut" }}
      className={`group relative flex items-center ${isUser ? "justify-end" : "justify-start"}`}
    >
      {time && (
        <span className="pointer-events-none absolute right-full mr-3 hidden whitespace-nowrap text-[11px] text-subtle opacity-0 transition-opacity group-hover:opacity-100 md:block">
          {time}
        </span>
      )}
      <div className="w-fit max-w-[80%]">
        <div
          className={`whitespace-pre-wrap rounded-2xl px-4 py-2 text-sm leading-6 ${
            isUser
              ? "bg-accent-primary text-white"
              : "bg-tertiary text-primary"
          }`}
        >
          {children}
        </div>
      </div>
    </motion.div>
  );
}
