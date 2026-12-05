import { Suspense } from "react";

import PluginClient from "./plugin-client";

export default function PluginPage() {
  return (
    <Suspense>
      <PluginClient />
    </Suspense>
  );
}
