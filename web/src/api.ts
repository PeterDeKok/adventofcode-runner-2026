// Hand-written mirror of the Go API types (internal/server/views.go).

export interface UnlockRef { day: number; at: string }
export interface DayTile {
  day: number; unlock: string; locked: boolean; stars: number;
  story_parts: number; input: boolean; best_wall_ns?: number;
}
export interface Ready {
  cookie: "stored" | "rejected" | "missing" | "test" | "error"; contact: boolean;
  contract: string; repo: string; executors: Record<string, boolean>;
}
export interface State {
  year: number; now: string; mode: "live" | "test"; auto_fetch: boolean; gateway: string;
  next_unlock?: UnlockRef; stars: number; days: DayTile[]; ready: Ready;
  running?: Running;
}
/** The command the service is running; others are refused until it ends. */
export interface Running { args: string[]; started: string }
export interface Metrics {
  wall_ns?: number; user_ns?: number; sys_ns?: number; peak_rss?: number;
  instructions?: number; self_ns?: number; build_ns?: number;
}
export type Verdict = "correct" | "wrong" | "unverified" | "timed_out" | "failed";
export interface Run {
  id: string; at: string; year: number; day: number; part: number;
  input: string; input_kind: "input" | "sample"; personal?: boolean;
  answer?: string; expected?: string; expected_provenance?: string;
  verdict: Verdict; reason?: string; gate?: boolean;
  executor?: string; mode: string; repo?: string; form?: string; commit?: string; dirty?: boolean;
  metrics: Metrics; measurement_version: number;
  seq: number; label: string;
}
export interface Sample {
  id: string; short: string; index: number; part: number; expected: string;
  provenance: "suggested" | "confirmed"; input: string; last?: Run;
}
export interface Submission {
  schema: number; year: number; day: number; part: number; answer: string;
  outcome: "accepted" | "wrong" | "too_soon" | "wrong_level" | "unknown";
  hint?: string; wait_secs?: number; at: string; response?: string;
}
export interface Preview {
  year: number; day: number; part: number; answer: string; cooldown_until: string;
  wrong: Submission[] | null; bounds?: string; refusal?: string;
}
export interface Part {
  part: number; accepted?: string; best_wall_ns?: number; latest?: Run;
  default_answer?: string; from_run?: number; preview?: Preview; wrong_count: number;
}
export interface DayView {
  year: number; day: number; unlock: string; locked: boolean; title: string;
  articles: string[]; input: boolean; samples: Sample[]; runs: Run[];
  submissions: Submission[]; parts: Part[];
}
export interface CommandResult {
  code: number; stdout: string; stderr: string; args: string[]; took_ns: number;
  changed: boolean; confirm?: { prompt: string; nonce: string };
  busy?: boolean; cancelled?: boolean;
}
export interface Completion { text: string; help: string }
/** Self-update state (GET /api/update). */
export interface UpdateInfo {
  version: string; current: string; release: boolean; mode: "auto" | "notify" | "off";
  latest: string; checked_at: string; available: boolean; major: boolean; error?: string;
  waiting?: string; restart?: string; can_restart: boolean; windows: string[] | null;
}

export function sessionToken(): string {
  const meta = document.querySelector('meta[name="aoc-session"]');
  if (meta) return meta.getAttribute("content") ?? "";
  const m = /token=([0-9a-f]+)/.exec(location.hash); // `npm run dev` only
  return m ? m[1] : "";
}

export class ApiError extends Error {}

export class Api {
  constructor(private token: string, private year?: number) {}

  private async call<T>(path: string, init?: RequestInit): Promise<T> {
    const res = await fetch(path, {
      ...init,
      headers: { "X-AOC-Token": this.token, "Content-Type": "application/json", ...(init?.headers ?? {}) },
    });
    const body = await res.json().catch(() => ({ error: res.statusText }));
    if (!res.ok) throw new ApiError((body as { error?: string }).error ?? res.statusText);
    return body as T;
  }

  private q(): string { return this.year ? `?year=${this.year}` : ""; }

  state(): Promise<State> { return this.call(`/api/state${this.q()}`); }
  day(day: number): Promise<DayView> { return this.call(`/api/day/${day}${this.q()}`); }
  command(line: string, confirm?: string): Promise<CommandResult> {
    return this.call("/api/command", { method: "POST", body: JSON.stringify({ line, confirm }) });
  }
  update(): Promise<UpdateInfo> { return this.call("/api/update"); }
  updateCheck(): Promise<UpdateInfo> { return this.call("/api/update/check", { method: "POST" }); }
  updateApply(major: boolean): Promise<UpdateInfo> {
    return this.call("/api/update/apply", { method: "POST", body: JSON.stringify({ major }) });
  }
  restart(): Promise<{ restarting: boolean }> { return this.call("/api/restart", { method: "POST" }); }
  cancel(): Promise<{ cancelled: boolean; args?: string[] }> {
    return this.call("/api/cancel", { method: "POST" });
  }
  async complete(line: string): Promise<Completion[]> {
    const r = await this.call<{ items: Completion[] }>(`/api/complete?line=${encodeURIComponent(line)}`);
    return r.items;
  }
  events(onChange: (day: number) => void): () => void {
    const es = new EventSource(`/api/events?token=${this.token}`);
    es.onmessage = (e) => {
      try { onChange((JSON.parse(e.data) as { day: number }).day); } catch { /* ignore */ }
    };
    return () => es.close();
  }
}
