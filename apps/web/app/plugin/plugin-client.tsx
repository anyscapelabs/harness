"use client";

import { useEffect, useRef, useState } from "react";
import { useSearchParams } from "next/navigation";
import {
  IoCheckmarkOutline,
  IoExtensionPuzzleOutline,
} from "react-icons/io5";

import { useArrowScroll } from "@/hooks/use-arrow-scroll";
import {
  useActivateIntegration,
  useChatState,
  useConfirmIntegration,
  useConnectIntegration,
} from "@/hooks/use-chat";
import { useToolkits } from "@/hooks/use-toolkits";

type Plugin = {
  slug: string;
  name: string;
  logo?: string;
};

const fallbackPlugins: Plugin[] = [
  { slug: "googlesuper", name: "Google" },
  { slug: "slack", name: "Slack" },
  { slug: "notion", name: "Notion" },
  { slug: "hubspot", name: "HubSpot" },
  { slug: "shopify", name: "Shopify" },
];

function PluginLogo({
  slug,
  name,
  logo,
}: {
  slug: string;
  name: string;
  logo?: string;
}) {
  const [failed, setFailed] = useState(false);

  return (
    <span className="flex shrink-0 items-center justify-center text-primary">
      {!failed ? (
        // eslint-disable-next-line @next/next/no-img-element
        <img
          src={logo || `https://logos.composio.dev/api/${slug}`}
          alt={name}
          onError={() => setFailed(true)}
          className="h-6 w-6 object-contain"
        />
      ) : (
        <IoExtensionPuzzleOutline size={20} />
      )}
    </span>
  );
}

export default function PluginClient() {
  const searchParams = useSearchParams();
  const chatState = useChatState();
  const connectIntegration = useConnectIntegration();
  const confirmIntegration = useConfirmIntegration();
  const activateIntegration = useActivateIntegration();
  const [connectError, setConnectError] = useState<string | null>(null);
  const confirmedRef = useRef(false);
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);

  const connectedProvider = searchParams.get("connected");

  useEffect(() => {
    if (!connectedProvider || confirmedRef.current) {
      return;
    }
    confirmedRef.current = true;
    confirmIntegration
      .mutateAsync(connectedProvider)
      .then(() => {
        const url = new URL(window.location.href);
        url.searchParams.delete("connected");
        window.history.replaceState(null, "", url.pathname + url.search);
        return activateIntegration.mutateAsync(connectedProvider);
      })
      .catch((err) => {
        setConnectError(
          err instanceof Error ? err.message : "Unable to confirm connection",
        );
      });
  }, [connectedProvider, confirmIntegration, activateIntegration]);

  const toolkitsQuery = useToolkits();
  const plugins: Plugin[] = toolkitsQuery.data?.toolkits?.length
    ? toolkitsQuery.data.toolkits.map((toolkit) => ({
        slug: toolkit.slug,
        name: toolkit.name,
        logo: toolkit.logo,
      }))
    : toolkitsQuery.isError
      ? []
      : fallbackPlugins;

  const integrations = chatState.data?.integrations ?? [];

  const statusFor = (slug: string) =>
    integrations.find(
      (item) =>
        item.provider === slug ||
        (slug === "googlesuper" && item.provider === "google"),
    )?.status;

  const handleConnect = async (provider: string) => {
    setConnectError(null);
    try {
      const redirectUrl = `${window.location.origin}/plugin?connected=${provider}`;
      const result = await connectIntegration.mutateAsync({
        provider,
        redirectUrl,
      });
      if (result.auth_url) {
        window.location.assign(result.auth_url);
      }
    } catch (err) {
      setConnectError(
        err instanceof Error ? err.message : "Unable to start connection",
      );
    }
  };

  return (
    <main
      ref={scrollRef}
      tabIndex={0}
      className="flex min-h-0 flex-1 flex-col overflow-y-auto outline-none [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <div className="flex min-h-full w-full flex-col">
        <div className="sticky top-0 z-10">
          <div className="relative">
            <div className="pointer-events-none absolute inset-0 bg-primary/40 backdrop-blur-md [mask-image:linear-gradient(to_bottom,black_35%,transparent)]" />
            <header className="relative mx-auto flex w-full max-w-xl px-4 pt-6 pb-4">
              <h1 className="text-2xl font-medium text-primary">Plugin</h1>
            </header>
          </div>
        </div>

        <div className="mx-auto w-full max-w-xl flex-1 px-4 pb-6">
          <div className="rounded-2xl bg-secondary p-5">
            {plugins.map((plugin, index) => {
              const status = statusFor(plugin.slug);
              const connected = status === "connected";
              const pending =
                connectIntegration.isPending &&
                connectIntegration.variables?.provider === plugin.slug;
              return (
                <div key={plugin.slug}>
                  {index > 0 && (
                    <div className="my-3 border-t border-[var(--bg-quaternary)]" />
                  )}
                  <div className="flex items-center justify-between px-2 py-1">
                    <div className="flex min-w-0 items-center gap-3">
                      <PluginLogo
                        slug={plugin.slug}
                        name={plugin.name}
                        logo={plugin.logo}
                      />
                      <span className="truncate text-sm font-medium text-primary">
                        {plugin.name}
                      </span>
                    </div>
                    {connected ? (
                      <span className="flex shrink-0 items-center gap-1 rounded-full bg-accent-green/15 px-4 py-1.5 text-sm font-medium text-accent-green">
                        <IoCheckmarkOutline size={18} />
                        Connected
                      </span>
                    ) : (
                      <button
                        type="button"
                        disabled={pending}
                        onClick={() => void handleConnect(plugin.slug)}
                        className="shrink-0 cursor-pointer rounded-full border border-[var(--bg-quaternary)] px-4 py-1.5 text-sm text-primary transition-colors hover:bg-tertiary disabled:cursor-default disabled:opacity-60"
                      >
                        {pending ? "Connecting..." : "Connect"}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>

          {toolkitsQuery.isError && (
            <p role="alert" className="mt-4 text-xs text-accent-danger">
              Unable to load plugins.
            </p>
          )}
          {connectError && (
            <p role="alert" className="mt-4 text-xs text-accent-danger">
              {connectError}
            </p>
          )}
        </div>
      </div>
    </main>
  );
}
