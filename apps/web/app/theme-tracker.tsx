"use client";

import { useLayoutEffect } from "react";

const QUERY = "(prefers-color-scheme: dark)";

export function ThemeTracker() {
  useLayoutEffect(() => {
    const media = window.matchMedia(QUERY);

    const apply = (matches: boolean) => {
      document.documentElement.classList.toggle("dark", matches);
    };

    const onChange = (event: MediaQueryListEvent) => apply(event.matches);

    apply(media.matches);
    media.addEventListener("change", onChange);

    return () => media.removeEventListener("change", onChange);
  }, []);

  return null;
}
