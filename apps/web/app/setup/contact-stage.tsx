"use client";

import { useState } from "react";
import { motion } from "framer-motion";

import { useToast } from "@/components/toast";

import { useOnboardingContact } from "@/hooks/use-onboarding";
import { useCheckVerification, useStartVerification, useWhatsAppOptIn } from "@/hooks/use-contact";

const COUNTRIES = [
  { name: "South Africa", dial: "27", timezone: "Africa/Johannesburg" },
  { name: "Zimbabwe", dial: "263", timezone: "Africa/Harare" },
  { name: "Zambia", dial: "260", timezone: "Africa/Lusaka" },
  { name: "Botswana", dial: "267", timezone: "Africa/Gaborone" },
];

function toE164(dial: string, national: string) {
  const digits = national.replace(/\D/g, "").replace(/^0+/, "");
  if (digits.length < 7) {
    return "";
  }
  return `+${dial}${digits}`;
}

export function ContactStage({
  flow,
  onDone,
}: {
  flow: string;
  onDone: () => void;
}) {
  const saveContact = useOnboardingContact();
  const startVerification = useStartVerification();
  const checkVerification = useCheckVerification();
  const whatsappOptIn = useWhatsAppOptIn();
  const [country, setCountry] = useState(COUNTRIES[0]);
  const [phone, setPhone] = useState("");
  const [whatsapp, setWhatsapp] = useState("");
  const [sameWhatsApp, setSameWhatsApp] = useState(true);
  const [callConsent, setCallConsent] = useState(true);
  const [whatsappConsent, setWhatsappConsent] = useState(true);
  const [saved, setSaved] = useState(false);
  const [verified, setVerified] = useState(false);
  const [codeSent, setCodeSent] = useState(false);
  const [code, setCode] = useState("");
  const [whatsappInfo, setWhatsappInfo] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const { showToast } = useToast();

  const phoneE164 = toE164(country.dial, phone);
  const whatsappE164 = sameWhatsApp ? phoneE164 : toE164(country.dial, whatsapp);
  const busy =
    saveContact.isPending ||
    startVerification.isPending ||
    checkVerification.isPending ||
    whatsappOptIn.isPending;

  const sendCode = async () => {
    setInfo(null);
    try {
      await startVerification.mutateAsync();
      setCodeSent(true);
      setInfo("We sent a 6-digit code by SMS.");
    } catch (err) {
      setCodeSent(false);
      setInfo(
        err instanceof Error
          ? `${err.message}. You can continue and verify later in settings.`
          : "Verification is unavailable right now. You can continue and verify later.",
      );
    }
  };

  const handleSave = async () => {
    setInfo(null);
    if (!flow) {
      showToast("This setup link expired. Reload the page.");
      return;
    }
    if (!phoneE164) {
      showToast("Enter a valid phone number.");
      return;
    }
    if (!sameWhatsApp && !whatsappE164) {
      showToast("Enter a valid WhatsApp number.");
      return;
    }
    try {
      await saveContact.mutateAsync({
        phone: phoneE164,
        whatsapp: whatsappE164,
        callConsent,
        whatsappConsent,
        timezone: country.timezone,
        quietHoursStart: "21:00",
        quietHoursEnd: "08:00",
        flow,
      });
      setSaved(true);
      await sendCode();
    } catch (err) {
      showToast(err instanceof Error ? err.message : "Unable to save your number.");
    }
  };

  const handleVerify = async () => {
    try {
      await checkVerification.mutateAsync(code);
      setVerified(true);
      setInfo("Phone verified.");
    } catch (err) {
      showToast(err instanceof Error ? err.message : "That code did not match.");
    }
  };

  const handleWhatsAppConnect = async () => {
    setWhatsappInfo(null);
    try {
      const result = await whatsappOptIn.mutateAsync();
      setWhatsappInfo(
        result.whatsapp_instructions ??
          "Opt-in requested. Reply YES on WhatsApp to confirm.",
      );
    } catch (err) {
      showToast(
        err instanceof Error ? err.message : "Unable to start WhatsApp opt-in.",
      );
    }
  };

  return (
    <motion.div
      key="contact"
      initial={{ opacity: 0, y: 8 }}
      animate={{ opacity: busy ? 0.6 : 1, y: 0, scale: busy ? 0.995 : 1 }}
      exit={{ opacity: 0, y: -8 }}
      transition={{ duration: 0.4, ease: "easeInOut" }}
      className="mt-6 flex flex-1 flex-col items-center justify-center"
    >
      <div className="flex w-96 flex-col gap-2 text-left">
        <h1 className="text-3xl text-primary">How should Argus reach you?</h1>
        <p className="text-sm text-secondary">
          When something is urgent, Argus can call or message you.
        </p>

        <div className="mt-4 flex gap-2">
          <select
            aria-label="Country code"
            value={country.dial}
            onChange={(event) => {
              const next = COUNTRIES.find((item) => item.dial === event.target.value);
              if (next) {
                setCountry(next);
                setSaved(false);
                setVerified(false);
                setCodeSent(false);
              }
            }}
            className="w-32 cursor-pointer rounded-full bg-tertiary px-3 py-3 text-sm text-primary outline-none"
          >
            {COUNTRIES.map((item) => (
              <option key={item.dial} value={item.dial}>
                +{item.dial}
              </option>
            ))}
          </select>
          <input
            type="tel"
            inputMode="tel"
            placeholder="Phone number"
            value={phone}
            onChange={(event) => {
              setPhone(event.target.value);
              setSaved(false);
              setVerified(false);
              setCodeSent(false);
            }}
            autoComplete="tel"
            className="min-w-0 flex-1 rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
          />
        </div>

        <label className="mt-3 flex cursor-pointer items-center gap-2 text-sm text-secondary">
          <input
            type="checkbox"
            checked={sameWhatsApp}
            onChange={(event) => {
              setSameWhatsApp(event.target.checked);
              setSaved(false);
              setVerified(false);
              setCodeSent(false);
            }}
            className="h-4 w-4 accent-[var(--accent-blue)]"
          />
          Use this number for WhatsApp
        </label>

        {!sameWhatsApp && (
          <input
            type="tel"
            inputMode="tel"
            placeholder="WhatsApp number"
            value={whatsapp}
            onChange={(event) => {
              setWhatsapp(event.target.value);
              setSaved(false);
              setVerified(false);
              setCodeSent(false);
            }}
            autoComplete="tel"
            className="w-full rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
          />
        )}

        <label className="mt-2 flex cursor-pointer items-start gap-2 text-sm text-secondary">
          <input
            type="checkbox"
            checked={callConsent}
            onChange={(event) => setCallConsent(event.target.checked)}
            className="mt-0.5 h-4 w-4 accent-[var(--accent-blue)]"
          />
          Argus may call me about urgent matters
        </label>
        <label className="flex cursor-pointer items-start gap-2 text-sm text-secondary">
          <input
            type="checkbox"
            checked={whatsappConsent}
            onChange={(event) => setWhatsappConsent(event.target.checked)}
            className="mt-0.5 h-4 w-4 accent-[var(--accent-blue)]"
          />
          Argus may send me WhatsApp messages
        </label>

        {!saved ? (
          <motion.button
            type="button"
            onClick={handleSave}
            disabled={busy}
            whileTap={{ scale: 0.98 }}
            className="mt-4 flex w-full cursor-pointer items-center justify-center rounded-full bg-foreground px-6 py-3 text-sm text-background disabled:cursor-default disabled:opacity-60"
          >
            {saveContact.isPending ? "Saving..." : "Continue"}
          </motion.button>
        ) : (
          <div className="mt-4 flex flex-col gap-3 rounded-2xl bg-secondary p-4">
            {verified ? (
              <>
                <p className="text-sm text-primary">
                  Phone verified. Connect WhatsApp now or later in settings.
                </p>
                {whatsappConsent ? (
                  <button
                    type="button"
                    onClick={handleWhatsAppConnect}
                    disabled={busy}
                    className="w-fit cursor-pointer rounded-full bg-tertiary px-4 py-2 text-sm text-primary disabled:cursor-default disabled:opacity-60"
                  >
                    {whatsappOptIn.isPending ? "Connecting..." : "Connect WhatsApp"}
                  </button>
                ) : (
                  <p className="text-xs text-subtle">
                    Enable WhatsApp consent to connect.
                  </p>
                )}
                {whatsappInfo && (
                  <p role="status" className="text-xs text-secondary">
                    {whatsappInfo}
                  </p>
                )}
                <button
                  type="button"
                  onClick={onDone}
                  className="w-fit cursor-pointer rounded-full bg-foreground px-4 py-2 text-sm text-background"
                >
                  Continue
                </button>
              </>
            ) : (
              <>
                <p className="text-sm text-primary">
                  {codeSent ? "Enter the code we sent to " + phoneE164 : "Verify your number"}
                </p>
                {codeSent && (
                  <div className="flex gap-2">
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
                      onClick={handleVerify}
                      disabled={busy || code.length !== 6}
                      className="cursor-pointer rounded-full bg-foreground px-4 py-3 text-sm text-background disabled:cursor-default disabled:opacity-60"
                    >
                      Verify
                    </button>
                  </div>
                )}
                <div className="flex items-center justify-between gap-2">
                  {!codeSent && (
                    <button
                      type="button"
                      onClick={sendCode}
                      disabled={busy}
                      className="cursor-pointer text-xs text-accent-blue underline underline-offset-2"
                    >
                      Send code
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={onDone}
                    className="cursor-pointer text-xs text-subtle underline underline-offset-2"
                  >
                    Continue without verifying
                  </button>
                </div>
              </>
            )}
          </div>
        )}

        <button
          type="button"
          onClick={onDone}
          className="mt-2 cursor-pointer text-center text-xs text-subtle underline underline-offset-2"
        >
          Set up later
        </button>

        {info && (
          <p role="status" className="text-xs text-secondary">
            {info}
          </p>
        )}
      </div>
    </motion.div>
  );
}
