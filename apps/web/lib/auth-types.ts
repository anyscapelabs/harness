export type StartEmailResponse = {
  challenge_id: string;
  email: string;
};

export type VerifyEmailResponse = {
  ticket: string;
  next_path: string;
  created: boolean;
  tenant_id: string;
  flow_token: string;
  email: string;
};

export type MeResponse = {
  user: {
    id: string;
    email: string;
    tenant_id: string;
    onboarding_state: string;
  };
  next_path: string;
  created: boolean;
  tenant_id: string;
};

export type OnboardingResponse = {
  next_path: string;
  state: string;
};

export type ChatMessage = {
  id: string;
  role: "assistant" | "user" | "tool";
  kind:
    | "text"
    | "connection_card"
    | "approval_card"
    | "channel_source_card"
    | "document_card"
    | "hidden";
  content: string;
  tool_name?: string;
  tool_call_id?: string;
  payload: string;
  created_at: string;
};

export type IntegrationItem = {
  provider: string;
  status: "disconnected" | "pending" | "activating" | "connected";
  external_id?: string;
  auth_url?: string;
  updated_at: string;
};

export type ChatStateResponse = {
  agent_onboarding: boolean;
  just_seeded?: boolean;
  job_active?: boolean;
  first_name: string;
  business_name: string;
  messages: ChatMessage[];
  integrations: IntegrationItem[];
};

export type ToolPermission = {
  action: string;
  mode: "ask_always" | "never_ask";
  updated_at?: string;
};

export type ConnectIntegrationResponse = {
  provider: string;
  status: string;
  auth_url?: string;
};
