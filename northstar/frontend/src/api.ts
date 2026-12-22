import { createClient } from "@supabase/supabase-js";
import { useQuery } from "@tanstack/react-query";

const supabaseURL = import.meta.env.VITE_SUPABASE_URL;
const supabaseKey = import.meta.env.VITE_SUPABASE_PUBLISHABLE_KEY;
export const supabase = supabaseURL && supabaseKey
  ? createClient(supabaseURL, supabaseKey, { auth: { persistSession: false, autoRefreshToken: true, detectSessionInUrl: false, flowType: "implicit" } })
  : null;
const base = (import.meta.env.VITE_API_BASE_URL || "").replace(/\/$/, "");

export type Auth = { token: string; org?: string };
export type Mode = "demo" | "paper";
export type Scope = { org_id: string; user_id: string; organization: string; mode: Mode; role: "master" | "client" | "admin" };
export type Member = { active: Scope; memberships: Scope[]; aal: string };
export type Account = {
  id: string; name: string; venue: string; owner_id: string | null; authorized: boolean; connected: boolean; enabled: boolean;
  copy_buy: boolean; copy_sell: boolean; copy_exit: boolean; balance: string; max_qty: string; max_notional: string;
  max_exposure: string; max_daily_loss: string; max_daily_trades: number; max_positions: number; multiplier: string;
  allocation: string; updated_at: string;
  shark_wallet_status: "verified" | "rejected" | "unavailable" | null;
};
export type Execution = {
  id: string; cmd_id: string; account_id: string; name: string; venue: string; pair: string; strategy: string; side: string; order_type: string;
  quantity: string; requested: string; submitted_quantity: string | null; filled_quantity: string; fill_price: string | null;
  state: string; reason: string; created_at: string; finished_at: string | null; submission_ms: number | null;
  queue_ms: number | null; fill_ms: number | null; filled_at: string | null; fee: string; realized: string;
};
export type Position = {
  account_id: string; name: string; venue: string; pair: string; strategy: string; quantity: string;
  average_entry: string; mark_price: string; cost_basis: string; unrealized: string;
};
export type Fill = {
  job_id: string; name: string; venue: string; pair: string; side: string; strategy: string; quantity: string;
  fill_price: string; fee: string; realized: string; filled_at: string;
};
export type EventRow = {
  id: string; kind: string; name?: string; account_id?: string; actor_id?: string; ts: string;
  details: { reason?: string; stopped?: boolean; venue?: string; job_id?: string };
};
export type Preferences = { report_timezone: string; in_app: boolean };
export type Summary = {
  report_timezone: string; months: { month: string; realized: string; fees: string; fills: number }[];
  total: number; connected: number; active: number; balance: string; realized: string; fees: string;
  fills: number; fills_today: number; wins: number; losses: number; positions: number; unrealized: string;
  exposure: string; executions: number; successful: number; failed: number; partial: number; pending: number;
  submission_ms: number | null; fill_ms: number | null; stopped: boolean; venue_stops: Record<string, boolean>;
  series: { day: string; realized: string; fees: string; fills: number }[];
};
export type Preview = { id: string; name: string; venue: string; quantity: string; estimated: string; reason: string };

export class APIError extends Error {
  constructor(message: string, public code: string, public requestId: string | undefined) { super(message); }
}

export async function request<T>(path: string, auth?: Auth, options: RequestInit = {}): Promise<T> {
  const headers = new Headers(options.headers);
  if (auth?.token) headers.set("Authorization", "Bearer " + auth.token);
  if (auth?.org) headers.set("X-Organization", auth.org);
  if (options.body) headers.set("Content-Type", "application/json");
  const response = await fetch(base + "/api/v1" + path, { ...options, headers, credentials: "omit" });
  const body = await response.json().catch(() => null);
  if (!response.ok || !body?.success) throw new APIError(body?.message || "The API is unavailable.", body?.error_code || "UNAVAILABLE", body?.request_id);
  return body.data as T;
}

export function useData<T>(path: string, auth: Auth, enabled = true) {
  return useQuery({ queryKey: ["data", auth.org, path], queryFn: ({ signal }) => request<T>(path, auth, { signal }), enabled, refetchInterval: 15000 });
}

export function streamURL() {
  const url = new URL(base + "/api/v1/stream", window.location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  return url;
}
