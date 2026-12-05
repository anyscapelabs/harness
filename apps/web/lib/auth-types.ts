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
    | "draft_reply_card"
    | "whatsapp_draft_card"
    | "call_card"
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
  activity?: string;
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

export type ToolkitItem = {
  slug: string;
  name: string;
  logo: string;
};

export type ContactStatus = {
  phone: string;
  phone_verified: boolean;
  call_consent: boolean;
  call_enabled: boolean;
  whatsapp: string;
  whatsapp_opted_in: boolean;
  whatsapp_consent: boolean;
  whatsapp_pending: boolean;
  timezone: string;
  quiet_hours_start: string;
  quiet_hours_end: string;
  calls_available: boolean;
  whatsapp_available: boolean;
  whatsapp_instructions?: string;
};

export type InboxItem = {
  id: string;
  title: string;
  body: string;
  action: string;
  urgency: "normal" | "urgent";
  status: "open" | "in_progress" | "done" | "dismissed";
  source: string;
  due_at: string;
  routine_id: string;
  created_at: string;
  updated_at: string;
  completed_at: string;
};

export type Routine = {
  id: string;
  title: string;
  instructions: string;
  schedule: string;
  cron: string;
  timezone: string;
  status: "active" | "paused";
  next_run_at: string;
  last_run_at: string;
  last_status: string;
  created_at: string;
  updated_at: string;
};
