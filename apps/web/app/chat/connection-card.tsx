"use client";

import { motion } from "framer-motion";
import { useState } from "react";
import { IoExtensionPuzzleOutline } from "react-icons/io5";

import { useWatchers } from "@/hooks/use-watchers";

export type ConnectionCardData = {
  name: string;
  icon: string;
  logo?: string;
  provider?: string;
  status?: string;
};

export function ConnectionCard({
  data,
  onConnect,
  pending = false,
  animate = true,
}: {
  data: ConnectionCardData;
  onConnect?: () => void;
  pending?: boolean;
  animate?: boolean;
}) {
  const [logoFailed, setLogoFailed] = useState(false);
  const connected = data.status === "connected";
  const rawSlug = data.provider || data.icon || "";
  const slug = rawSlug === "google" ? "googlesuper" : rawSlug;
  const logoUrl = data.logo || (slug ? `https://logos.composio.dev/api/${slug}` : "");
  const showLogo = Boolean(logoUrl) && !logoFailed;
  const watchers = useWatchers(slug, connected);
  const watching = watchers.data?.watchers.some((watcher) => watcher.status === "watching") ?? false;

  return (
    <motion.div
      initial={animate ? { opacity: 0, y: 10, scale: 0.98 } : false}
      animate={{ opacity: 1, y: 0, scale: 1 }}
      transition={{ duration: 0.28, ease: "easeOut" }}
      className="flex w-72 items-center gap-2 rounded-full bg-foreground px-3 py-2 text-background"
    >
      <span className="flex h-11 w-11 shrink-0 items-center justify-center overflow-hidden rounded-full">
        {showLogo ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img
            src={logoUrl}
            alt={data.name}
            onError={() => setLogoFailed(true)}
            className="h-6 w-6 object-contain"
          />
        ) : (
          <IoExtensionPuzzleOutline size={22} />
        )}
      </span>
      <span className="min-w-0 flex-1 truncate text-base font-medium">
        {data.name}
      </span>
      <button
        type="button"
        onClick={onConnect}
        disabled={connected || pending || !onConnect}
        className="shrink-0 cursor-pointer rounded-full bg-background px-4 py-2 text-xs font-medium text-foreground transition-opacity hover:opacity-80 disabled:cursor-default disabled:opacity-60"
      >
        {connected ? (watching ? "Watching" : "Not watching") : pending ? "Connecting..." : "Connect"}
      </button>
    </motion.div>
  );
}
