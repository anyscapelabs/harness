"use client";

import { useRouter } from "next/navigation";
import { IoChevronForwardOutline } from "react-icons/io5";

import { useContact } from "@/hooks/use-contact";
import { ContactLoading, ContactShell, defaultContact } from "./contact-shared";

export default function ProfileContactPage() {
  const router = useRouter();
  const contact = useContact();

  if (contact.isLoading) {
    return <ContactLoading />;
  }

  const data = contact.data ?? defaultContact;

  const rows = [
    { label: "Your phone number", value: data.phone || "Not set", href: "/profile/contact/phone" },
    { label: "Your WhatsApp number", value: data.whatsapp || "Not set", href: "/profile/contact/whatsapp" },
    { label: "Timezone", value: data.timezone, href: "/profile/contact/timezone" },
    {
      label: "Quiet hours",
      value: `${data.quiet_hours_start} – ${data.quiet_hours_end}`,
      href: "/profile/contact/quiet-hours",
    },
    { label: "Phone verified", value: data.phone_verified ? "Verified" : "Not verified", href: "/profile/contact/phone" },
    { label: "Calls", value: data.call_enabled ? "On" : "Off", href: "/profile/contact/phone" },
    {
      label: "WhatsApp",
      value: data.whatsapp_opted_in ? "Connected" : "Not connected",
      href: "/profile/contact/whatsapp",
    },
  ];

  return (
    <ContactShell title="Contact settings" backLabel="Back to profile">
      <div className="mt-4 rounded-2xl bg-secondary p-5">
        {rows.map((row, index) => (
          <div key={row.label}>
            {index > 0 && (
              <div className="my-3 border-t border-[var(--bg-quaternary)]" />
            )}
            <button
              type="button"
              onClick={() => router.push(row.href)}
              className="flex w-full cursor-pointer items-center justify-between px-3 py-2 text-left"
            >
              <span className="text-sm text-primary">{row.label}</span>
              <span className="flex items-center gap-2">
                <span className="text-sm text-subtle">{row.value}</span>
                <IoChevronForwardOutline size={18} className="text-subtle" />
              </span>
            </button>
          </div>
        ))}
      </div>
    </ContactShell>
  );
}
