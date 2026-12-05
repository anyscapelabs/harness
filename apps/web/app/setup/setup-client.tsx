"use client";

import { Suspense, useEffect, useRef, useState } from "react";
import { useAuth } from "@clerk/react";
import { AnimatePresence, motion } from "framer-motion";
import { useRouter, useSearchParams } from "next/navigation";
import { ContactStage } from "./contact-stage";
import { ReadyStage } from "./ready-stage";
import { useOnboardingAbout, useOnboardingBusiness } from "@/hooks/use-onboarding";
import { useMe } from "@/hooks/use-auth";

const CATEGORIES = [
  "Retail",
  "E-commerce",
  "Food & Beverage",
  "Hospitality",
  "Professional Services",
  "Health & Wellness",
  "Beauty & Personal Care",
  "Fitness",
  "Education",
  "Real Estate",
  "Construction",
  "Creative & Media",
  "Technology",
  "Finance",
  "Transportation",
  "Home Services",
  "Other",
];

const CURRENCIES = ["USD", "ZWL", "ZAR"];

const COUNTRIES = ["South Africa", "Zimbabwe", "Zambia", "Botswana"];

const NAME_PATTERN = /^[A-Za-z][A-Za-z '-]*$/;

function SetupPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const flow = searchParams.get("flow") ?? "";
  const { isSignedIn } = useAuth({ treatPendingAsSignedOut: false });
  const me = useMe(Boolean(isSignedIn));
  const stepParam = searchParams.get("step");
  const [step, setStep] = useState(
    stepParam === "business"
      ? 2
      : stepParam === "contact"
        ? 3
        : stepParam === "ready"
          ? 4
          : 1,
  );
  const [isChecking, setIsChecking] = useState(false);
  const [firstName, setFirstName] = useState("");
  const [surname, setSurname] = useState("");
  const [businessName, setBusinessName] = useState("");
  const [category, setCategory] = useState<string | null>(null);
  const [customCategory, setCustomCategory] = useState("");
  const [currencies, setCurrencies] = useState<string[]>([]);
  const [country, setCountry] = useState("");
  const [isCountryOpen, setIsCountryOpen] = useState(false);
  const [dropUp, setDropUp] = useState(false);
  const countryRef = useRef<HTMLDivElement>(null);
  const countryButtonRef = useRef<HTMLButtonElement>(null);
  const about = useOnboardingAbout();
  const business = useOnboardingBusiness();

  useEffect(() => {
    if (flow || !me.data?.next_path) {
      return;
    }
    router.replace(me.data.next_path);
  }, [flow, me.data, router]);

  const toggleCountry = () => {
    if (!isCountryOpen && countryButtonRef.current) {
      const rect = countryButtonRef.current.getBoundingClientRect();
      const menuHeight = COUNTRIES.length * 44 + 16;
      setDropUp(window.innerHeight - rect.bottom < menuHeight);
    }
    setIsCountryOpen((open) => !open);
  };

  useEffect(() => {
    const handlePointerDown = (event: MouseEvent) => {
      if (
        countryRef.current &&
        !countryRef.current.contains(event.target as Node)
      ) {
        setIsCountryOpen(false);
      }
    };

    document.addEventListener("mousedown", handlePointerDown);
    return () => document.removeEventListener("mousedown", handlePointerDown);
  }, []);

  const toggleCurrency = (currency: string) => {
    setCurrencies((current) =>
      current.includes(currency)
        ? current.filter((item) => item !== currency)
        : [...current, currency],
    );
  };

  const handleContinue = async () => {
    const nextFirstName = firstName.trim();
    const nextSurname = surname.trim();
    if (
      isChecking ||
      !NAME_PATTERN.test(nextFirstName) ||
      !NAME_PATTERN.test(nextSurname) ||
      !flow
    ) {
      return;
    }
    setIsChecking(true);
    const result = await about
      .mutateAsync({ firstName: nextFirstName, surname: nextSurname, flow })
      .catch(() => null);
    setIsChecking(false);
    if (!result) {
      return;
    }
    window.history.replaceState(null, "", result.next_path);
    setStep(2);
  };

  const handleBusinessContinue = async () => {
    const nextBusinessName = businessName.trim();
    const nextCustomCategory = customCategory.trim();
    if (
      isChecking ||
      nextBusinessName.length < 2 ||
      !category ||
      !country ||
      currencies.length === 0 ||
      (category === "Other" && nextCustomCategory.length < 2) ||
      !flow
    ) {
      return;
    }
    setIsChecking(true);
    const result = await business
      .mutateAsync({
        businessName: nextBusinessName,
        category,
        customCategory: nextCustomCategory,
        currencies,
        country,
        flow,
      })
      .catch(() => null);
    setIsChecking(false);
    if (!result) {
      return;
    }
    window.history.replaceState(null, "", result.next_path);
    setStep(3);
  };

  if (step === 4) {
    return <ReadyStage flow={flow} />;
  }

  if (step === 3) {
    return (
      <main className="flex min-h-screen flex-col bg-primary p-4">
        <div className="mt-2 flex flex-1 gap-4">
          <section className="w-full max-w-2xl rounded-2xl bg-secondary" />
          <div className="flex flex-1 flex-col">
            <div className="flex justify-center">
              <div
                role="progressbar"
                aria-valuenow={75}
                aria-valuemin={0}
                aria-valuemax={100}
                className="h-2 w-80 overflow-hidden rounded-full bg-tertiary"
              >
                <div className="h-full w-3/4 rounded-full bg-accent-blue" />
              </div>
            </div>
            <ContactStage
              flow={flow}
              onDone={() => {
                window.history.replaceState(
                  null,
                  "",
                  "/setup?step=ready&flow=" + flow,
                );
                setStep(4);
              }}
            />
          </div>
        </div>
      </main>
    );
  }

  return (
    <main className="flex min-h-screen flex-col bg-primary p-4">
      <div className="mt-2 flex flex-1 gap-4">
        <section className="w-full max-w-2xl rounded-2xl bg-secondary" />
        <div className="flex flex-1 flex-col">
          <div className="flex justify-center">
            <div
              role="progressbar"
              aria-valuenow={step === 1 ? 25 : 50}
              aria-valuemin={0}
              aria-valuemax={100}
              className="h-2 w-80 overflow-hidden rounded-full bg-tertiary"
            >
              <motion.div
                animate={{ width: step === 1 ? "25%" : "50%" }}
                transition={{ duration: 0.5, ease: "easeInOut" }}
                className="h-full rounded-full bg-accent-blue"
              />
            </div>
          </div>
          <AnimatePresence mode="wait" initial={false}>
            {step === 1 ? (
              <motion.div
                key="name"
                initial={{ opacity: 0, y: 8 }}
                animate={{
                  opacity: isChecking ? 0.6 : 1,
                  y: 0,
                  scale: isChecking ? 0.995 : 1,
                }}
                exit={{ opacity: 0, y: -8 }}
                transition={{ duration: 0.4, ease: "easeInOut" }}
                className="flex flex-1 flex-col items-center justify-center gap-2 text-center"
              >
                <h1 className="text-3xl text-primary">
                  Welcome! Let&apos;s start with you
                </h1>
                <p className="text-sm text-secondary">
                  Argus will use your first name in every message
                </p>
                <div className="mt-4 flex w-96 flex-col gap-3">
                  <div className="flex w-full flex-row gap-3">
                    <input
                      type="text"
                      placeholder="First name"
                      value={firstName}
                      onChange={(event) => setFirstName(event.target.value)}
                      autoComplete="given-name"
                      className="min-w-0 flex-1 rounded-full bg-tertiary px-4 py-3 text-left text-sm text-primary placeholder:text-subtle outline-none"
                    />
                    <input
                      type="text"
                      placeholder="Surname"
                      value={surname}
                      onChange={(event) => setSurname(event.target.value)}
                      autoComplete="family-name"
                      className="min-w-0 flex-1 rounded-full bg-tertiary px-4 py-3 text-left text-sm text-primary placeholder:text-subtle outline-none"
                    />
                  </div>
                  <motion.button
                    type="button"
                    onClick={handleContinue}
                    disabled={isChecking}
                    aria-busy={isChecking}
                    animate={{ opacity: isChecking ? 0.65 : 1 }}
                    whileTap={{ scale: 0.98 }}
                    transition={{ duration: 0.3, ease: "easeInOut" }}
                    className="mt-4 flex w-full cursor-pointer items-center justify-center gap-2 rounded-full bg-foreground px-6 py-3 text-sm text-background disabled:cursor-default"
                  >
                    <AnimatePresence mode="wait" initial={false}>
                      <motion.span
                        key={isChecking ? "checking" : "continue"}
                        initial={{ opacity: 0, y: 4 }}
                        animate={{ opacity: 1, y: 0 }}
                        exit={{ opacity: 0, y: -4 }}
                        transition={{ duration: 0.2 }}
                      >
                        {isChecking ? "Checking..." : "Continue"}
                      </motion.span>
                    </AnimatePresence>
                  </motion.button>
                </div>
              </motion.div>
            ) : (
              <motion.div
                key="business"
                initial={{ opacity: 0, y: 8 }}
                animate={{
                  opacity: isChecking ? 0.6 : 1,
                  y: 0,
                  scale: isChecking ? 0.995 : 1,
                }}
                exit={{ opacity: 0, y: -8 }}
                transition={{ duration: 0.4, ease: "easeInOut" }}
                className="mt-6 flex flex-1 flex-col items-center justify-center"
              >
                <div className="flex w-96 flex-col gap-2 text-left">
                  <h1 className="text-3xl text-primary">Your Business</h1>
                  <p className="text-sm text-secondary">
                    Pick the closest category
                  </p>
                  <input
                    type="text"
                    placeholder="Business name"
                    value={businessName}
                    onChange={(event) => setBusinessName(event.target.value)}
                    autoComplete="organization"
                    className="mt-4 w-full rounded-full bg-tertiary px-4 py-3 text-left text-sm text-primary placeholder:text-subtle outline-none"
                  />
                  <div className="mt-6 flex flex-col gap-3 text-left">
                    <h2 className="text-lg text-primary">Currency</h2>
                    <div className="flex flex-wrap gap-2">
                      {CURRENCIES.map((currency) => (
                        <button
                          key={currency}
                          type="button"
                          onClick={() => toggleCurrency(currency)}
                          className={`cursor-pointer rounded-full px-4 py-2 text-sm transition-colors ${
                            currencies.includes(currency)
                              ? "bg-accent-blue text-background"
                              : "bg-tertiary text-primary hover:bg-quaternary"
                          }`}
                        >
                          {currency}
                        </button>
                      ))}
                    </div>
                  </div>
                  <div className="mt-6 flex flex-col gap-3 text-left">
                    <h2 className="text-lg text-primary">Country</h2>
                    <div ref={countryRef} className="relative">
                      <button
                        ref={countryButtonRef}
                        type="button"
                        onClick={toggleCountry}
                        aria-haspopup="listbox"
                        aria-expanded={isCountryOpen}
                        className="flex w-full cursor-pointer items-center justify-between rounded-full bg-tertiary px-4 py-3 text-left text-sm outline-none"
                      >
                        <span
                          className={country ? "text-primary" : "text-subtle"}
                        >
                          {country || "Select country"}
                        </span>
                        <svg
                          viewBox="0 0 20 20"
                          fill="currentColor"
                          aria-hidden="true"
                          className={`h-4 w-4 text-primary transition-transform ${
                            isCountryOpen ? "rotate-180" : ""
                          }`}
                        >
                          <path
                            fillRule="evenodd"
                            d="M5.23 7.21a.75.75 0 011.06.02L10 11.06l3.71-3.83a.75.75 0 111.08 1.04l-4.25 4.39a.75.75 0 01-1.08 0L5.21 8.27a.75.75 0 01.02-1.06z"
                            clipRule="evenodd"
                          />
                        </svg>
                      </button>
                      <AnimatePresence>
                        {isCountryOpen && (
                          <motion.div
                            initial={{ opacity: 0, y: dropUp ? 4 : -4 }}
                            animate={{ opacity: 1, y: 0 }}
                            exit={{ opacity: 0, y: dropUp ? 4 : -4 }}
                            transition={{ duration: 0.15 }}
                            role="listbox"
                            className={`absolute z-10 max-h-60 w-full overflow-y-auto rounded-2xl bg-secondary p-1 shadow-lg ${
                              dropUp ? "bottom-full mb-2" : "mt-2"
                            }`}
                          >
                            {COUNTRIES.map((item) => (
                              <button
                                key={item}
                                type="button"
                                role="option"
                                aria-selected={country === item}
                                onClick={() => {
                                  setCountry(item);
                                  setIsCountryOpen(false);
                                }}
                                className={`flex w-full cursor-pointer items-center rounded-xl px-3 py-2 text-left text-sm transition-colors hover:bg-tertiary ${
                                  country === item
                                    ? "text-accent-blue"
                                    : "text-primary"
                                }`}
                              >
                                {item}
                              </button>
                            ))}
                          </motion.div>
                        )}
                      </AnimatePresence>
                    </div>
                  </div>
                  <div className="mt-6 flex flex-col gap-3 text-left">
                    <h2 className="text-lg text-primary">Category</h2>
                    <div className="flex flex-wrap gap-2">
                      {CATEGORIES.map((item) => (
                        <button
                          key={item}
                          type="button"
                          onClick={() => setCategory(item)}
                          className={`cursor-pointer rounded-full px-4 py-2 text-sm transition-colors ${
                            category === item
                              ? "bg-accent-blue text-background"
                              : "bg-tertiary text-primary hover:bg-quaternary"
                          }`}
                        >
                          {item}
                        </button>
                      ))}
                    </div>
                    {category === "Other" && (
                      <input
                        type="text"
                        value={customCategory}
                        onChange={(event) =>
                          setCustomCategory(event.target.value)
                        }
                        placeholder="Add your category"
                        className="w-full rounded-full bg-tertiary px-4 py-3 text-left text-sm text-primary placeholder:text-subtle outline-none"
                      />
                    )}
                  </div>
                  <motion.button
                    type="button"
                    onClick={handleBusinessContinue}
                    disabled={isChecking}
                    aria-busy={isChecking}
                    animate={{ opacity: isChecking ? 0.65 : 1 }}
                    whileTap={{ scale: 0.98 }}
                    transition={{ duration: 0.3, ease: "easeInOut" }}
                    className="mt-4 flex w-full cursor-pointer items-center justify-center gap-2 rounded-full bg-foreground px-6 py-3 text-sm text-background disabled:cursor-default"
                  >
                    <AnimatePresence mode="wait" initial={false}>
                      <motion.span
                        key={isChecking ? "checking" : "continue"}
                        initial={{ opacity: 0, y: 4 }}
                        animate={{ opacity: 1, y: 0 }}
                        exit={{ opacity: 0, y: -4 }}
                        transition={{ duration: 0.2 }}
                      >
                        {isChecking ? "Checking..." : "Continue"}
                      </motion.span>
                    </AnimatePresence>
                  </motion.button>
                </div>
              </motion.div>
            )}
          </AnimatePresence>
        </div>
      </div>
    </main>
  );
}

export default function SetupPage() {
  return (
    <Suspense fallback={null}>
      <SetupPageInner />
    </Suspense>
  );
}
