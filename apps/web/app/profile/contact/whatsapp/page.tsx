"use client";

import { useState } from "react";

import {
  useContact,
  useSaveContact,
  useTestWhatsApp,
  useWhatsAppDisconnect,
  useWhatsAppOptIn,
} from "@/hooks/use-contact";
import { ContactLoading, ContactShell, defaultContact } from "../contact-shared";

export default function ProfileContactWhatsAppPage() {
  const contact = useContact();
  const saveContact = useSaveContact();
  const whatsappOptIn = useWhatsAppOptIn();
  const whatsappDisconnect = useWhatsAppDisconnect();
  const testWhatsApp = useTestWhatsApp();

  const [whatsappDraft, setWhatsappDraft] = useState<string | null>(null);
  const [whatsappConsentDraft, setWhatsappConsentDraft] = useState<boolean | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);

  if (contact.isLoading) {
    return <ContactLoading />;
  }

  const data = contact.data ?? defaultContact;
  const whatsapp = whatsappDraft ?? data.whatsapp;
  const whatsappConsent = whatsappConsentDraft ?? data.whatsapp_consent;

  const handleSave = async () => {
    setError(null);
    setInfo(null);
    try {
      await saveContact.mutateAsync({
        phone: data.phone,
        whatsapp,
        callConsent: data.call_consent,
        whatsappConsent,
        timezone: data.timezone,
        quietHoursStart: data.quiet_hours_start,
        quietHoursEnd: data.quiet_hours_end,
      });
      setInfo("WhatsApp number saved.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to save WhatsApp number.");
    }
  };

  const handleWhatsAppOptIn = async () => {
    setError(null);
    setInfo(null);
    try {
      const result = await whatsappOptIn.mutateAsync();
      setInfo(result.whatsapp_instructions ?? "WhatsApp opt-in requested.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to start WhatsApp opt-in.");
    }
  };

  const handleTestWhatsApp = async () => {
    setError(null);
    setInfo(null);
    try {
      await testWhatsApp.mutateAsync();
      setInfo("Test WhatsApp sent.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to send the test message.");
    }
  };

  const busy =
    saveContact.isPending ||
    whatsappOptIn.isPending ||
    whatsappDisconnect.isPending ||
    testWhatsApp.isPending;

  return (
    <ContactShell title="WhatsApp number" backLabel="Back to contact settings">
      <div className="mt-4 flex flex-col gap-4">
        <section className="rounded-2xl bg-secondary p-5">
          <div className="grid gap-3">
            <label className="flex flex-col gap-1 text-xs text-secondary">
              Your WhatsApp number
              <input
                type="tel"
                inputMode="tel"
                placeholder="+27..."
                value={whatsapp}
                onChange={(event) => setWhatsappDraft(event.target.value)}
                className="rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
              />
            </label>
            <p className="text-xs text-subtle">
              Argus messages this number on WhatsApp from its own Argus number, not yours.
            </p>
            <label className="flex cursor-pointer items-start gap-2 text-sm text-secondary">
              <input
                type="checkbox"
                checked={whatsappConsent}
                onChange={(event) => setWhatsappConsentDraft(event.target.checked)}
                className="mt-0.5 h-4 w-4 accent-[var(--accent-blue)]"
              />
              Argus may send me WhatsApp messages
            </label>
            <button
              type="button"
              onClick={handleSave}
              disabled={busy}
              className="mt-1 w-fit justify-self-end cursor-pointer rounded-full bg-foreground px-4 py-3 text-sm text-background disabled:cursor-default disabled:opacity-60"
            >
              {saveContact.isPending ? "Saving..." : "Save"}
            </button>
          </div>
        </section>

        <section className="rounded-2xl bg-secondary p-5">
          <h2 className="text-sm font-medium text-primary">WhatsApp</h2>
          <p className="mt-1 text-xs text-secondary">
            {data.whatsapp_opted_in
              ? "WhatsApp is connected."
              : data.whatsapp_pending
                ? "Opt-in is pending. Follow the instructions below."
                : "Connect WhatsApp so Argus can message you."}
          </p>
          <div className="mt-3 flex flex-wrap gap-2">
            {!data.whatsapp_opted_in && (
              <button
                type="button"
                onClick={handleWhatsAppOptIn}
                disabled={busy}
                className="cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
              >
                Send opt-in
              </button>
            )}
            {data.whatsapp_opted_in && (
              <button
                type="button"
                onClick={() => void whatsappDisconnect.mutateAsync()}
                disabled={busy}
                className="cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
              >
                Disconnect
              </button>
            )}
            <button
              type="button"
              onClick={handleTestWhatsApp}
              disabled={busy || !data.whatsapp_opted_in}
              className="cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
            >
              Send test
            </button>
          </div>
        </section>

        {info && !error && (
          <p role="status" className="text-xs text-secondary">
            {info}
          </p>
        )}
        {error && (
          <p role="alert" className="text-xs text-accent-danger">
            {error}
          </p>
        )}
      </div>
    </ContactShell>
  );
}
