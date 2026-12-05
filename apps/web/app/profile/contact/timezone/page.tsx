"use client";

import { useState } from "react";
import {
  IoCheckmarkOutline,
  IoChevronDownOutline,
} from "react-icons/io5";

import { useContact, useSaveContact } from "@/hooks/use-contact";
import { ContactLoading, ContactShell, defaultContact } from "../contact-shared";

const TIMEZONES = [
  "Africa/Johannesburg",
  "Africa/Harare",
  "Africa/Lusaka",
  "Africa/Gaborone",
];

export default function ProfileContactTimezonePage() {
  const contact = useContact();
  const saveContact = useSaveContact();

  const [timezoneDraft, setTimezoneDraft] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);

  if (contact.isLoading) {
    return <ContactLoading />;
  }

  const data = contact.data ?? defaultContact;
  const timezone = timezoneDraft ?? data.timezone;

  const handleSave = async () => {
    setError(null);
    setInfo(null);
    try {
      await saveContact.mutateAsync({
        phone: data.phone,
        whatsapp: data.whatsapp,
        callConsent: data.call_consent,
        whatsappConsent: data.whatsapp_consent,
        timezone,
        quietHoursStart: data.quiet_hours_start,
        quietHoursEnd: data.quiet_hours_end,
      });
      setInfo("Timezone saved.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to save timezone.");
    }
  };

  return (
    <ContactShell title="Timezone" backLabel="Back to contact settings">
      <section className="mt-4 rounded-2xl bg-secondary p-5">
        <div className="grid gap-3">
          <div className="flex flex-col gap-1 text-xs text-secondary">
            <span>Timezone</span>
            <div className="relative">
              <button
                type="button"
                aria-haspopup="listbox"
                aria-expanded={open}
                onClick={() => setOpen((value) => !value)}
                className="flex w-full cursor-pointer items-center justify-between rounded-full bg-tertiary px-4 py-3 text-sm text-primary"
              >
                <span>{timezone.replace("Africa/", "")}</span>
                <IoChevronDownOutline size={16} className="text-subtle" />
              </button>
              {open && (
                <div
                  role="listbox"
                  className="absolute inset-x-0 top-full z-10 mt-2 overflow-hidden rounded-2xl bg-tertiary shadow-lg ring-1 ring-[var(--bg-quaternary)]"
                >
                  {TIMEZONES.map((item) => (
                    <button
                      key={item}
                      type="button"
                      role="option"
                      aria-selected={item === timezone}
                      onClick={() => {
                        setTimezoneDraft(item);
                        setOpen(false);
                      }}
                      className={`flex w-full cursor-pointer items-center justify-between px-4 py-3 text-left text-sm ${
                        item === timezone
                          ? "text-primary"
                          : "text-subtle hover:text-primary"
                      }`}
                    >
                      <span>{item.replace("Africa/", "")}</span>
                      {item === timezone && (
                        <IoCheckmarkOutline size={16} className="text-primary" />
                      )}
                    </button>
                  ))}
                </div>
              )}
            </div>
          </div>
          <button
            type="button"
            onClick={handleSave}
            disabled={saveContact.isPending}
            className="mt-1 w-fit justify-self-end cursor-pointer rounded-full bg-foreground px-4 py-3 text-sm text-background disabled:cursor-default disabled:opacity-60"
          >
            {saveContact.isPending ? "Saving..." : "Save"}
          </button>
        </div>
      </section>

      {info && !error && (
        <p role="status" className="mt-4 text-xs text-secondary">
          {info}
        </p>
      )}
      {error && (
        <p role="alert" className="mt-4 text-xs text-accent-danger">
          {error}
        </p>
      )}
    </ContactShell>
  );
}
