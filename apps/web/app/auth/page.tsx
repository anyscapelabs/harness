"use client";

import { Suspense, useEffect, useRef, useState } from "react";
import { useAuth, useSignIn } from "@clerk/react";
import { AnimatePresence, motion } from "framer-motion";
import { useRouter, useSearchParams } from "next/navigation";
import { FcGoogle } from "react-icons/fc";

import { useMe, useStartEmail, useVerifyEmail } from "@/hooks/use-auth";
import { IosSpinner } from "@/components/ios-spinner";
import { useToast } from "@/components/toast";
import { getDeviceId, getDeviceName } from "@/lib/device";

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;
const CODE_PATTERN = /^\d{6}$/;

function AuthPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { isLoaded: authLoaded, isSignedIn, signOut } = useAuth({
    treatPendingAsSignedOut: false,
  });
  const { signIn } = useSignIn();
  const startEmail = useStartEmail();
  const verifyEmail = useVerifyEmail();
  const [email, setEmail] = useState("");
  const [code, setCode] = useState("");
  const [challengeId, setChallengeId] = useState("");
  const [step, setStep] = useState<"email" | "otp">("email");
  const [navigating, setNavigating] = useState(false);
  const [googlePending, setGooglePending] = useState(false);
  const { showToast } = useToast();
  const sessionErrorShown = useRef<string | null>(null);
  const oauthPending = searchParams.get("oauth") === "1";
  const me = useMe(Boolean(authLoaded && isSignedIn), oauthPending);
  const restoringSession = Boolean(authLoaded && isSignedIn && !me.isError);
  const sessionError =
    authLoaded && isSignedIn && me.isError
      ? me.error instanceof Error
        ? me.error.message
        : "Unable to load your account"
      : null;

  useEffect(() => {
    if (!me.isError && me.data?.next_path) {
      router.replace(me.data.next_path);
    }
  }, [me.data, me.isError, router]);

  useEffect(() => {
    if (!sessionError) {
      sessionErrorShown.current = null;
      return;
    }
    if (sessionErrorShown.current === sessionError) {
      return;
    }
    sessionErrorShown.current = sessionError;
    showToast(`Signed in, but could not load your account (${sessionError}).`);
  }, [sessionError, showToast]);

  const handleSubmit = async () => {
    if (step === "email") {
      if (!EMAIL_PATTERN.test(email.trim()) || startEmail.isPending) {
        return;
      }
      try {
        const result = await startEmail.mutateAsync({
          email: email.trim(),
          deviceId: getDeviceId(),
          deviceName: getDeviceName(),
        });
        setChallengeId(result.challenge_id);
        setStep("otp");
      } catch (err) {
        showToast(err instanceof Error ? err.message : "Unable to send verification code");
      }
      return;
    }

    if (
      !CODE_PATTERN.test(code) ||
      verifyEmail.isPending ||
      navigating ||
      !authLoaded ||
      !signIn
    ) {
      return;
    }

    try {
      const result = await verifyEmail.mutateAsync({
        challengeId,
        code,
        deviceId: getDeviceId(),
        deviceName: getDeviceName(),
      });

      setNavigating(true);
      if (isSignedIn) {
        await signOut();
      }
      if (signIn.status !== null) {
        await signIn.reset();
      }
      const { error: ticketError } = await signIn.ticket({ ticket: result.ticket });
      if (ticketError) {
        setNavigating(false);
        showToast(ticketError.longMessage || ticketError.message || "Unable to sign in");
        return;
      }
      const { error: finalizeError } = await signIn.finalize();
      if (finalizeError) {
        setNavigating(false);
        showToast(finalizeError.longMessage || finalizeError.message || "Unable to complete sign in");
        return;
      }
      router.replace(result.next_path);
    } catch (err) {
      setNavigating(false);
      showToast(err instanceof Error ? err.message : "Unable to verify code");
    }
  };

  const handleGoogle = async () => {
    if (!authLoaded || !signIn || googlePending) {
      return;
    }
    setGooglePending(true);
    try {
      if (isSignedIn) {
        await signOut();
      }
      if (signIn.status !== null) {
        await signIn.reset();
      }
      const { error } = await signIn.sso({
        strategy: "oauth_google",
        redirectCallbackUrl: `${window.location.origin}/sso-callback`,
        redirectUrl: `${window.location.origin}/auth?oauth=1`,
      });
      if (error) {
        setGooglePending(false);
        showToast(error.longMessage || error.message || "Unable to continue with Google");
      }
    } catch (err) {
      setGooglePending(false);
      showToast(err instanceof Error ? err.message : "Unable to continue with Google");
    }
  };

  const isPending = step === "otp" ? verifyEmail.isPending : startEmail.isPending;

  return (
    <main className="flex min-h-screen flex-col bg-primary p-4">
      <div className="mt-2 flex flex-1 gap-4">
        <section className="w-full max-w-2xl rounded-2xl bg-secondary" />
        <div className="flex flex-1 flex-col items-center justify-center gap-2 text-center">
          <span className="text-3xl text-primary">Argus Harness</span>
          <p className="text-lg text-secondary">
            Your hands on agent for small businesses.
            <br />
            Less busywork, more business.
          </p>
          {sessionError ? (
            <div className="mt-6 flex w-80 flex-col items-center gap-3">
              <button
                type="button"
                onClick={() => me.refetch()}
                disabled={me.isFetching}
                className="flex w-80 cursor-pointer items-center justify-center gap-2 rounded-full bg-foreground px-6 py-3 text-sm text-background transition-opacity hover:opacity-90 disabled:cursor-default disabled:opacity-70"
              >
                {me.isFetching ? <IosSpinner size={18} className="text-background" /> : "Try again"}
              </button>
              <button
                type="button"
                onClick={() => signOut()}
                className="flex w-80 cursor-pointer items-center justify-center rounded-full bg-tertiary px-6 py-3 text-sm text-primary transition-opacity hover:opacity-90"
              >
                Sign out
              </button>
            </div>
          ) : (
            <>
              <button
                type="button"
                onClick={handleGoogle}
                disabled={googlePending || !authLoaded || !signIn}
                aria-busy={googlePending}
                className="mt-6 flex w-80 cursor-pointer items-center justify-center gap-2 rounded-full bg-foreground px-6 py-3 text-sm text-background transition-opacity hover:opacity-90 disabled:cursor-default disabled:opacity-70"
              >
                {googlePending ? (
                  <IosSpinner size={18} className="text-background" />
                ) : (
                  <>
                    <FcGoogle size={18} />
                    Continue with Google
                  </>
                )}
              </button>
              <div className="mt-4 flex w-80 items-center gap-3 text-sm text-subtle">
                <span className="h-px flex-1 bg-tertiary" />
                <span>or</span>
                <span className="h-px flex-1 bg-tertiary" />
              </div>
              <div className="mt-4 flex w-80 flex-col gap-3">
                <input
                  type="email"
                  value={email}
                  onChange={(event) => setEmail(event.target.value)}
                  placeholder="Email address"
                  autoComplete="email"
                  className="w-80 rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
                />
                <AnimatePresence initial={false}>
                  {step === "otp" && (
                    <motion.input
                      key="otp"
                      initial={{ opacity: 0, y: -6 }}
                      animate={{ opacity: 1, y: 0 }}
                      exit={{ opacity: 0, y: -6 }}
                      transition={{ duration: 0.25, ease: "easeInOut" }}
                      type="text"
                      inputMode="numeric"
                      value={code}
                      onChange={(event) =>
                        setCode(event.target.value.replace(/\D/g, "").slice(0, 6))
                      }
                      placeholder="Enter the 6-digit code"
                      autoComplete="one-time-code"
                      className="w-80 rounded-full bg-tertiary px-4 py-3 text-sm text-primary placeholder:text-subtle outline-none"
                    />
                  )}
                </AnimatePresence>
              </div>
              <motion.button
                type="button"
                onClick={handleSubmit}
                disabled={isPending || navigating}
                aria-busy={isPending}
                whileTap={{ scale: 0.98 }}
                className="mt-4 flex w-80 cursor-pointer items-center justify-center gap-2 rounded-full bg-foreground px-6 py-3 text-sm text-background transition-opacity hover:opacity-90 disabled:cursor-default disabled:opacity-70"
              >
                {isPending ? (
                  <span className="h-4 w-4 animate-spin rounded-full border-2 border-background/30 border-t-background" />
                ) : (
                  <span>{step === "otp" ? "Enter" : "Continue"}</span>
                )}
              </motion.button>
              <p className="mt-4 w-80 text-center text-xs text-subtle">
                By continuing, you agree to our{" "}
                <a
                  href="#"
                  className="text-accent-blue underline underline-offset-2 hover:opacity-80"
                >
                  Terms of Service
                </a>{" "}
                and acknowledge that your data will be processed in accordance with
                our{" "}
                <a
                  href="#"
                  className="text-accent-blue underline underline-offset-2 hover:opacity-80"
                >
                  Privacy Policy
                </a>
                .
              </p>
            </>
          )}
        </div>
      </div>
      <AnimatePresence>
        {(restoringSession || navigating || Boolean(me.data?.next_path)) && (
          <motion.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            className="fixed inset-0 z-50 flex items-center justify-center bg-primary"
          >
            <IosSpinner size={28} className="text-accent-blue" />
          </motion.div>
        )}
      </AnimatePresence>
    </main>
  );
}

export default function AuthPage() {
  return (
    <Suspense fallback={null}>
      <AuthPageInner />
    </Suspense>
  );
}
