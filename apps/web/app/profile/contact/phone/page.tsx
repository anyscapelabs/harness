"use client";

import { useState } from "react";

import {
  useCheckVerification,
  useContact,
  useSaveContact,
  useSetCallEnabled,
  useStartVerification,
  useTestCall,
} from "@/hooks/use-contact";
import { ContactLoading, ContactShell, defaultContact } from "../contact-shared";

export default function ProfileContactPhonePage() {
  const contact = useContact();
  const saveContact = useSaveContact();
  const startVerification = useStartVerification();
  const checkVerification = useCheckVerification();
  const testCall = useTestCall();
  const setCallEnabled = useSetCallEnabled();

  const [phoneDraft, setPhoneDraft] = useState<string | null>(null);
  const [callConsentDraft, setCallConsentDraft] = useState<boolean | null>(null);
  const [code, setCode] = useState("");
  const [codeSent, setCodeSent] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);

  if (contact.isLoading) {
    return <ContactLoading />;
  }

  const data = contact.data ?? defaultContact;
  const phone = phoneDraft ?? data.phone;
  const callConsent = callConsentDraft ?? data.call_consent;

  const handleSave = async () => {
    setError(null);
    setInfo(null);
    try {
      await saveContact.mutateAsync({
        phone,
        whatsapp: data.whatsapp,
        callConsent,
        whatsappConsent: data.whatsapp_consent,
        timezone: data.timezone,
        quietHoursStart: data.quiet_hours_start,
        quietHoursEnd: data.quiet_hours_end,
      });
      setInfo("Phone number saved.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to save phone number.");
    }
  };

  const handleStartVerification = async () => {
    setError(null);
    setInfo(null);
    try {
      await startVerification.mutateAsync();
      setCodeSent(true);
      setInfo("We sent a 6-digit code by SMS.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to send a code.");
    }
  };

  const handleCheckVerification = async () => {
    setError(null);
    setInfo(null);
    try {
      await checkVerification.mutateAsync(code);
      setCode("");
      setCodeSent(false);
      setInfo("Phone verified.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "That code did not match.");
    }
  };

  const handleTestCall = async () => {
    setError(null);
    setInfo(null);
    try {
      await testCall.mutateAsync();
      setInfo("Test call queued.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Unable to place the test call.");
    }
  };

  const busy =
    saveContact.isPending ||
    startVerification.isPending ||
    checkVerification.isPending ||
    testCall.isPending ||
    setCallEnabled.isPending;

  return (
    <ContactShell title="Phone number" backLabel="Back to contact settings">
      <div className="mt-4 flex flex-col gap-4">
        <section className="rounded-2xl bg-secondary p-5">
          <div className="grid gap-3">
            <label className="flex flex-col gap-1 text-xs text-secondary">
              Your phone number
              <input
                type="tel"
                inputMode="tel"
                placeholder="+27..."
                value={phone}
                onChange={(event) => setPhoneDraft(event.target.value)}
                className="rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
              />
            </label>
            <p className="text-xs text-subtle">
              Argus calls this number. Calls come from Argus&apos;s own number, not yours.
            </p>
            <label className="flex cursor-pointer items-start gap-2 text-sm text-secondary">
              <input
                type="checkbox"
                checked={callConsent}
                onChange={(event) => setCallConsentDraft(event.target.checked)}
                className="mt-0.5 h-4 w-4 accent-[var(--accent-blue)]"
              />
              Argus may call me about urgent matters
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
          <h2 className="text-sm font-medium text-primary">Verification</h2>
          {!data.phone_verified ? (
            <>
              <p className="mt-1 text-xs text-secondary">
                Verify your number so Argus can call you.
              </p>
              {codeSent ? (
                <div className="mt-3 flex gap-2">
                  <input
                    type="text"
                    inputMode="numeric"
                    maxLength={6}
                    placeholder="6-digit code"
                    value={code}
                    onChange={(event) => setCode(event.target.value.replace(/\D/g, ""))}
                    className="min-w-0 flex-1 rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
                  />
                  <button
                    type="button"
                    onClick={handleCheckVerification}
                    disabled={busy || code.length !== 6}
                    className="cursor-pointer rounded-full bg-foreground px-4 py-3 text-sm text-background disabled:cursor-default disabled:opacity-60"
                  >
                    Verify
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  onClick={handleStartVerification}
                  disabled={busy}
                  className="mt-3 cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
                >
                  Send code
                </button>
              )}
            </>
          ) : (
            <p className="mt-1 text-xs text-secondary">
              Your phone is verified. Test the call flow before relying on it.
            </p>
          )}
        </section>

        <section className="rounded-2xl bg-secondary p-5">
          <div className="flex items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-medium text-primary">Urgent calls</h2>
              <p className="mt-1 text-xs text-secondary">
                Calls happen inside your quiet hours.
              </p>
            </div>
            <button
              type="button"
              onClick={() => void setCallEnabled.mutateAsync(!data.call_enabled)}
              disabled={busy}
              className={`cursor-pointer rounded-full px-4 py-2 text-sm disabled:cursor-default disabled:opacity-60 ${
                data.call_enabled
                  ? "bg-accent-green/15 text-accent-green"
                  : "bg-tertiary text-subtle"
              }`}
            >
              {data.call_enabled ? "On" : "Off"}
            </button>
          </div>
          <button
            type="button"
            onClick={handleTestCall}
            disabled={busy || !data.calls_available}
            className="mt-3 cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
          >
            Send test call
          </button>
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
