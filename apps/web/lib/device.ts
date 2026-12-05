const DEVICE_KEY = "argus_device_id";

export function getDeviceId(): string {
  const existing = window.localStorage.getItem(DEVICE_KEY);
  if (existing) {
    return existing;
  }
  const created = crypto.randomUUID();
  window.localStorage.setItem(DEVICE_KEY, created);
  return created;
}

export function getDeviceName(): string {
  const agent = navigator.userAgent;
  const browser = agent.includes("Edg/")
    ? "Edge"
    : agent.includes("Chrome/")
      ? "Chrome"
      : agent.includes("Safari/")
        ? "Safari"
        : agent.includes("Firefox/")
          ? "Firefox"
          : "Browser";
  const platform = navigator.platform || "Web";
  return `${browser} on ${platform}`.slice(0, 120);
}
