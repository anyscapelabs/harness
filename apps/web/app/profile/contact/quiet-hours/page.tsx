"use client";

import { useState } from "react";

import { useContact, useSaveContact } from "@/hooks/use-contact";
import { ContactLoading, ContactShell, defaultContact } from "../contact-shared";

export default function ProfileContactQuietHoursPage() {
  const contact = useContact();
  const saveContact = useSaveContact();

  const [quietStartDraft, setQuietStartDraft] = useState<string | null>(null);
  const [quietEndDraft, setQuietEndDraft] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);

  if (contact.isLoading) {
    return <ContactLoading />;
  }

  const data = contact.data ?? defaultContact;
  const quietStart = quietStartDraft ?? data.quiet_hours_start;
  const quietEnd = quietEndDraft ?? data.quiet_hours_end;

  const handleSave = async () => {
    setError(null);
    setInfo(null);
    try {
      await saveContact.mutateAsync({
        phone: data.phone,
        whatsapp: data.whatsapp,
        callConsent: data.call_consent,
        whatsappConsent: data.whatsapp_consent,
        timezone: data.timezone,
        quietHoursStart: quietStart,
        quietHoursEnd: quietEnd,
      });
      setInfo("Quiet hours saved.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to save quiet hours.");
    }
  };

  return (
    <ContactShell title="Quiet hours" backLabel="Back to contact settings">
      <section className="mt-4 rounded-2xl bg-secondary p-5">
        <div className="grid gap-3">
          <div className="grid grid-cols-2 gap-2">
            <label className="flex flex-col gap-1 text-xs text-secondary">
              Quiet from
              <input
                type="time"
                value={quietStart}
                onChange={(event) => setQuietStartDraft(event.target.value)}
                className="rounded-full bg-tertiary px-3 py-3 text-sm text-primary outline-none"
              />
            </label>
            <label className="flex flex-col gap-1 text-xs text-secondary">
              Quiet to
              <input
                type="time"
                value={quietEnd}
                onChange={(event) => setQuietEndDraft(event.target.value)}
                className="rounded-full bg-tertiary px-3 py-3 text-sm text-primary outline-none"
              />
            </label>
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
