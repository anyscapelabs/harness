import { IoLogoWhatsapp, IoMailOutline } from "react-icons/io5";
import { MessageBubble } from "./message-bubble";

export type ChannelSource = {
  channel: "whatsapp" | "email";
  summary: string;
};

const CHANNELS = {
  whatsapp: {
    label: "WhatsApp",
    icon: IoLogoWhatsapp,
    bg: "bg-accent-green/15",
    text: "text-accent-green",
  },
  email: {
    label: "Email",
    icon: IoMailOutline,
    bg: "bg-accent-blue/15",
    text: "text-accent-blue",
  },
} as const;

export function ChannelSourceCard({ source }: { source: ChannelSource }) {
  const meta = CHANNELS[source.channel];
  const Icon = meta.icon;

  return (
    <div className="relative">
      <svg
        aria-hidden
        viewBox="0 0 28 28"
        className="pointer-events-none absolute left-0 top-0 h-7 w-7 fill-none stroke-current text-subtle"
        strokeWidth={1.5}
        strokeLinecap="round"
      >
        <path d="M24 10C16 10 16 14 16 20V24" />
      </svg>
      <div className="flex items-center gap-2 pl-7">
        <span
          className={`flex h-5 w-5 items-center justify-center rounded-md ${meta.bg} ${meta.text}`}
        >
          <Icon size={12} />
        </span>
        <span className="text-xs font-medium text-secondary">
          Received via {meta.label}
        </span>
      </div>
      <div className="mt-2">
        <MessageBubble role="agent">{source.summary}</MessageBubble>
      </div>
    </div>
  );
}
