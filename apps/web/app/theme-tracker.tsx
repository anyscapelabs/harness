"use client";

import { useLayoutEffect } from "react";

const QUERY = "(prefers-color-scheme: dark)";

export function ThemeTracker() {
  useLayoutEffect(() => {
    const media = window.matchMedia(QUERY);

    const apply = (matches: boolean) => {
      const stored = window.localStorage.getItem("appearance-theme");
      const dark =
        stored === "dark" ? true : stored === "light" ? false : matches;
      document.documentElement.classList.toggle("dark", dark);
    };

    const onChange = (event: MediaQueryListEvent) => apply(event.matches);

    apply(media.matches);
    media.addEventListener("change", onChange);

    return () => media.removeEventListener("change", onChange);
  }, []);

  return null;
}
