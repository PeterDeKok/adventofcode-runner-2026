// Hand-written mirror of the Go API types (internal/server/views.go).
import { eventHub, type EventHub } from "./sharedstream";
import type { PageIndex } from "./outview";

export interface UnlockRef { day: number; at: string }
/** An on-demand fetch of a day (internal/server/fetchq.go). */
export interface FetchState { state: "queued" | "fetching" | "failed"; error?: string; at: string }
export interface DayTile {
  day: number; unlock: string; locked: boolean; stars: number;
  story_parts: number; input: boolean; fetch?: FetchState;
  /** The solved parts' times, timed ones only: the year overview's, so the blocks add up to the header total. */
  times?: PartTime[];
}
export interface Ready {
  cookie: "stored" | "rejected" | "missing" | "off" | "locked" | "test" | "error"; store: "agent" | "file" | "none";
  cookie_why?: string; contact: boolean;
  contract: string; repo: string; executors: Record<string, boolean>; runs: string;
}
export interface State {
  year: number; now: string; mode: "live" | "test"; auto_fetch: boolean; gateway: string;
  next_unlock?: UnlockRef; stars: number; days: DayTile[]; ready: Ready;
  running?: Running;
  years: YearRef[]; default_year: number;
  early_code?: EarlyPending; // an announced creation of a day's code (code before unlock)
  upcoming?: Upcoming; // the pre-unlock check of the current event's next day (any year shown)
}
/**
 * One thing in the way of an unlock (internal/readiness Problem): its fix is
 * the button action, else the command. "ask" is the browser's own (notification permission).
 */
export interface Problem {
  code: "cookie" | "vm" | "daemon" | "code" | "notify" | "clock" | "watch";
  text: string; cmd?: string; info?: boolean;
  action?: "unlock" | "warm" | "new" | "watch" | "ask";
  dir?: string; // code: the day's directory
  watch_year?: number; watch_day?: number; watch_part?: number; watch_solution?: string; // watch: the watcher to move
}
/** The pre-unlock check (internal/readiness Upcoming): from 10 minutes before the unlock until 10 minutes before the next. */
export interface Upcoming {
  year: number; day: number; at: string; from: string; to: string;
  story: boolean; dir?: string; notify_unlock: boolean; problems: Problem[];
}
/** A day's code about to be created by the daemon (skip: POST .../code/skip). */
export interface EarlyPending { year: number; day: number; at: string; dir: string }
/** A day's code before unlock (internal/server/daycode.go): planned, announced, or what happened. */
export interface EarlyCode {
  state: "off" | "waiting" | "pending" | "created" | "exists" | "skipped" | "failed";
  at?: string; dir: string; repo?: string; files?: string[]; repo_files?: string[]; error?: string;
  by?: "daemon" | "new"; // who created it (absent: the daemon); new: aoc new or n
}
/** When the story and input came in (the first successful response), else why the latest failed. */
export interface Fetched { story?: string; story_error?: string; input?: string; input_error?: string }
/** An event year for the year picker; data: anything stored locally. */
export interface YearRef { year: number; days: number; stars: number; data: boolean }
/** The command the service is running; others are refused until it ends. */
export interface Running { args: string[]; started: string }
export interface Metrics {
  wall_ns?: number; user_ns?: number; sys_ns?: number; peak_rss?: number;
  instructions?: number; self_ns?: number; build_ns?: number;
  solve_ns?: number; // the solve call alone, timed by aoc's harness (aoc.toml timing = "harness")
}
export type Verdict = "correct" | "wrong" | "unverified" | "timed_out" | "failed" | "cancelled"; // cancelled: reason says why (cancel button, client gone, watcher, shutdown)
export interface Run {
  id: string; at: string; year: number; day: number; part: number; solution?: string;
  input: string; input_kind: "input" | "sample"; personal?: boolean;
  params?: Record<string, string>; // a sample run's params (AOC_PARAM_*); absent: none
  answer?: string; expected?: string; expected_provenance?: string;
  verdict: Verdict; reason?: string; gate?: boolean;
  executor?: string; mode: string; repo?: string; form?: string; commit?: string; dirty?: boolean;
  metrics: Metrics; measurement_version: number;
  timing?: "harness" | "process"; // harness: metrics.solve_ns is the runtime; process: the harness was asked for but not used (timing_note)
  timing_note?: string;
  bench?: string; // VM runs: canonical / non-canonical: …, or the dev VM's label; "turbo off (bench mode)" added while benchmark mode was on
  seq: number; label: string;
  output?: boolean; // what it printed is recorded (GET .../runs/{id}/output)
  files?: number; files_cut?: boolean; // what it wrote to AOC_OUT (GET .../runs/{id}/files)
  code?: string; // hash of the day's code the run saw (DayView.code_hash: the code now)
  trigger?: "watch"; // absent: a run someone asked for (aoc run, r, t)
  refused?: "known wrong" | "out of bounds"; // submitting this answer would be refused
  differs?: string; // runs or benchmarks of this code on this input gave different answers: "#4 7291 · #6 7290"
  variant?: "speed" | "debug" | "draw" | "profile"; // the run mode (absent: older runs, which count as speed); profile: aoc profile, never a runtime
  profile?: ProfileInfo; // profile runs: the loop and its baseline (the rest is in profile.json)
  printed?: { out?: number; err?: number; build?: number; cut_at_ns?: number; cap?: number; more?: boolean }; // bytes printed, kept or not
  files_dropped?: { files: number; bytes?: number; why?: string[] }; // AOC_OUT files not kept
  output_note?: string; // "output cut at 4 MiB after 49 ms · 2.1 GiB printed" (absent: nothing cut)
  files_note?: string; // "3 files dropped (64 MiB limit)" (absent: none)
}
/** What a profile run's record says about it (internal/runs ProfileInfo). */
export interface ProfileInfo {
  calls: number; samples?: number; target?: number;
  median_ns?: number; // the loop's median solve call, profiling on: not a benchmark
  repeatable?: "consistent" | "unchecked" | string;
  of?: "head"; // the HEAD snapshot profiled as the baseline
  baseline?: string; baseline_kind?: "committed" | "previous"; report?: string;
}
/** profile.json, schema 1 (internal/profile Report). Shares are 0..1; ns are of the whole loop unless "per call". */
export interface ProfileReport {
  schema: number;
  meta: {
    harness: string; go?: string; calls: number; cpu_calls: number; alloc_calls: number; trace_calls: number;
    median_ns: number; min_ns: number; loop_ns: number; target: number; stop: string; repeatable: string;
    alloc_note?: string; trace_note?: string; trace_bytes?: number;
  };
  samples: number; total_ns: number; gc_share: number;
  paths: ProfilePath[] | null; hot: ProfileFunc[] | null; funcs: ProfileFunc[] | null; patterns: ProfilePattern[] | null;
  has_allocs: boolean; allocs_per_call: number; bytes_per_call: number;
  baseline: { kind?: "committed" | "previous" | string; run?: string; label?: string; note?: string };
  diff?: ProfileDiff | null;
  notes?: string[] | null; files: string[] | null;
}
export interface ProfilePath { frames: string[]; ns: number; share: number }
export interface ProfileFunc {
  name: string; display: string; flat_ns: number; cum_ns: number; flat: number; cum: number; per_call_ns: number;
  allocs?: number; bytes?: number; not_inlined?: boolean; inline_cost?: number; escapes?: number; bounds_checks?: number; file?: string;
}
export interface ProfilePattern { label: string; func?: string; share: number; via: string[] | null }
export interface ProfileDelta { name: string; before_ns: number; after_ns: number }
export interface ProfileDiff {
  median_before_ns: number; median_after_ns: number;
  allocs_before?: number; allocs_after?: number; bytes_before?: number; bytes_after?: number; has_allocs: boolean;
  funcs: ProfileDelta[] | null; paths: ProfileDelta[] | null;
}
/** A run's AOC_OUT files (GET .../files): where to load them from, the folder on disk, and whether a host Go toolchain is there (pprof / trace web UIs). */
export interface RunFiles { base: string; dir?: string; files: { name: string; size: number }[]; host_go?: boolean }
/** A pprof / trace web UI for one of a profile run's files (POST .../tool). */
export type ProfileTool = "pprof-cpu" | "pprof-allocs" | "trace";
/** One watch run after a save (internal/watch Result). */
export interface WatchResult {
  at: string; part: number; code?: string; samples: number; passed: number; blocked?: boolean;
  sample_note?: string; error?: string;
  input?: { id: string; verdict: Verdict; answer?: string; reason?: string; wall_ns?: number; solve_ns?: number };
}
/** A day's watcher: re-runs on save (internal/watch Status). */
export interface WatchStatus {
  year: number; day: number; part: number; solution?: string; samples_only?: boolean; repo: string;
  mode?: string; // the mode choice it runs with (absent: auto)
  state: "idle" | "queued" | "samples" | "input"; started: string; last_save?: string; runs: number;
  last?: WatchResult; dashboard: boolean; clients: number; how: string; idle_ns: number;
  /** The last check ran nothing: the code is what it was last checked against. */
  unchanged?: WatchBaseline;
}
/** What a watcher compares the code with: the latest run (#run) of the part, or the untouched template. */
export interface WatchBaseline { code: string; run?: number; template?: boolean }
/** One piece of a run's recorded output, as it was printed. */
export interface Chunk { at_ns: number; stream: "out" | "err" | "build" | "cut" | "trim"; data: string }
/** A view of a recording read in pages: stdout and stderr together, either, or the build output. */
export type OutputView = "all" | "out" | "err" | "build";
export interface Sample {
  id: string; short: string; index: number; part: number; expected: string;
  provenance: "suggested" | "confirmed"; input: string; last?: Run;
  /** The part's params (answers.toml [pN.params]): passed to its runs as AOC_PARAM_<NAME>. */
  params?: Record<string, string>;
  /** An edited sample: the text it was first made from (the story finds its block by it). */
  original?: string;
}
/** A sample (part absent) or one part that is out: declined, deleted, replaced by an edit, withdrawn by a newer parser (aoc samples suggest -refresh), or dropped before declines were remembered. */
export interface DeclinedSample {
  id: string; short: string; part?: number; how: "declined" | "deleted" | "edited" | "withdrawn" | "dropped"; at?: string;
  replaced_by?: string; // edited: the new sample's short ID
  p1?: InputAnswer; p2?: InputAnswer; // the answers it had
  input: string; // its text, the first 4 KiB
}
/** An input's known answer for a part (answers.toml; internal/inputs Answer). */
export interface InputAnswer { value: string; provenance: "accepted" | "attested" | "suggested" | "confirmed"; at?: string; params?: Record<string, string> }
/** One stored entry of a day (internal/server/inputs.go inputView): your input, a hand-placed one, or a sample. */
export interface InputEntry {
  id: string; short: string; kind: "input" | "sample"; personal?: boolean;
  index?: number; // samples: "sample N"
  label?: string; owner?: string; p1?: InputAnswer; p2?: InputAnswer;
}
/** A blank-line separated block: first line (from 0), lines, lengths. */
export interface Section { start: number; lines: number; min_len: number; max_len: number }
/** Facts about an input's text (internal/inputs Stats); lengths count characters. */
export interface InputStats {
  bytes: number; lines: number; min_len: number; max_len: number; final_newline: boolean;
  chars: { char: string; count: number }[];
  grid?: { w: number; h: number; rare: { char: string; at: [number, number][] }[] }; // all lines equally long; rare: x,y from 0
  sections?: { count: number; list: Section[] };
  numbers?: { count: number; min: string; max: string; negatives: boolean; max_digits: number };
  traps: string[];
}
/** One line of a slice, cut at 200 characters (cut; len is the full length). */
export interface InputLine { n: number; text: string; len: number; cut?: boolean }
/** The drawer's view of an entry: lines [from, from + lines.length) of total. */
export interface InputDetail extends InputEntry { path: string; stats?: InputStats; from: number; lines: InputLine[]; total: number }
export interface Submission {
  schema: number; year: number; day: number; part: number; answer: string;
  outcome: "accepted" | "wrong" | "too_soon" | "wrong_level" | "unknown";
  hint?: string; wait_secs?: number; at: string; response?: string;
}
/** A reason to doubt an answer (internal/submit Warning): warnings need one
 * acknowledgement before the usual confirmation, hints are only shown. */
export interface Warning { code: string; text: string }
/** One file of a commit, relative to the repo. */
export interface CommitFile { path: string; status: "added" | "modified" | "deleted" }
/** One commit of a plan, as `aoc commit` would make it. */
export interface PlannedCommit {
  type: string; scope?: string; part?: number; summary: string; body?: string;
  trailers?: { key: string; value: string }[] | null; files: CommitFile[]; empty?: boolean;
  stats?: { path: string }; // carries the README with the stats table of its own tree (that path is among files)
}
/** A day's commits, read from git: each part's solution commit (short hash, "" none); changed: the day's code changed since. */
export interface CommitStatus { day: number; parts: [string, string]; changed?: boolean }
/** GET /api/day/{day}/commit: what `aoc commit` would do with the dialog's choices (GET /api/commit/all: the catch-up, all set). */
export interface CommitPlan {
  year: number; day: number; part: number; solution?: string; type: string; suggested: string; why: string;
  choices: { path: string; status: CommitFile["status"]; shared?: boolean; repo?: boolean; stats?: boolean; excluded?: boolean }[];
  commits: PlannedCommit[]; others: { path: string; why: string }[];
  warnings: (Warning & { part?: number })[]; refusals: string[]; needs: string[];
  no_benchmark?: boolean; bench_parts?: number[]; bench?: string; fingerprint: string;
  speedup_hint?: string; // faster than the last committed Runtime, but a dev run on one side: why no Speedup and no perf suggestion
  all?: boolean; days?: number[];
  stale?: number; stale_summary?: string; // commits shared code: parts a stale re-bench would measure first ("4 parts over 3 days, 9 measurements, ~3 min")
  repo: string; types: { name: string; use: string }[];
}
export interface Preview {
  year: number; day: number; part: number; answer: string; cooldown_until: string;
  wrong: Submission[] | null; bounds?: string; refusal?: string;
  run_id?: string; run_seq?: number; // the run the answer came from (absent: typed)
  warnings?: Warning[]; hints?: Warning[];
}
/** A best time and where it comes from (server bestView): a benchmark median of the code now (canonical: it passed the gate), else its fastest correct dev run. */
export interface BestTime { ns: number; timing: "harness" | "process"; source: "run" | "bench"; canonical?: boolean; older_method?: boolean }
export interface Part {
  part: number; accepted?: string; latest?: Run;
  // The part's best time (main solution, the code now; the year overview's): the benchmark median of the code now, else its fastest correct dev run; best_canonical: that benchmark passed the gate (absent on a bench: ≈).
  best_ns?: number; best_timing?: "harness" | "process"; best_source?: "run" | "bench"; best_canonical?: boolean;
  best_older_method?: boolean; // that benchmark is of an older protocol: °
  default_answer?: string; from_run?: number; from_run_id?: string; preview?: Preview; wrong_count: number;
  from_watch?: boolean; stale?: boolean; // the default answer: from a watch run; from code that changed since
  best_by_solution?: Record<string, BestTime>;
  star?: Star; // solve times (absent: no accepted submission here)
}
/** An accepted part's solve times, in seconds: from unlock, and from your start (absent: none recorded). */
export interface Star { at: string; official_s: number; yours_s?: number; rank?: number }
/** A year-overview star; rank: your place on the private leaderboard (team snapshot). */
export interface Solve extends Star { day: number; part: number }
/** When you started a day (starts/<year>/dDD.json). */
export interface DayStart { at: string; trigger: "dashboard" | "new" | "run" | "submit" | "sample" | "edit" | "command"; command?: string }
export interface DayView {
  year: number; day: number; unlock: string; locked: boolean; title: string;
  articles: string[]; input: boolean; samples: Sample[]; runs: Run[];
  inputs: InputEntry[]; // every stored entry: your input, other inputs, samples (not the ones that are out)
  declined?: DeclinedSample[]; // the samples that are out, for [restore]
  submissions: Submission[]; parts: Part[];
  solutions: string[]; bench?: string; fetch?: FetchState;
  benchmarks: BenchVersion[]; bench_job?: "queued" | "running";
  bench_status?: BenchStatus; // that benchmark in detail, or the last one when it failed or measured nothing (cached)
  repo: string; code: boolean; // the year's solutions repo; the day has code there
  auto_fetch?: { state: "waiting" | "story" | "input"; at: string }; // the unlock watcher's progress
  code_hash?: string; watch?: WatchStatus; // the day's code now; its watcher (re-run on save)
  early_code?: EarlyCode; fetched: Fetched; code_dir?: string; // code before unlock; fetch times; the day's dir (managed)
  start?: DayStart; // when you started the day (absent: not yet, or before starts were recorded)
  commit?: CommitStatus; // the day's commits, from git (absent: no code, or no git repo)
  main_notes?: string[]; // timing = "harness": a solution's main differs from the Go day template (aoc replaces it; scaffold.MainNote)
}
/** The day's benchmark of your own code: queued (place in line, why it waits), running (phase, rounds), failed, or cached (nothing measured: the same code was, at reused). */
export interface BenchStatus {
  job: string; state: "queued" | "running" | "failed" | "cached"; part?: number; solution?: string;
  position?: number; deferred?: string; retry?: string;
  phase?: "starting" | "building" | "qualifying" | "warming up" | "measuring"; done?: number; total?: number; so_far_ns?: number;
  error?: string; finished?: string; reused?: string;
  queue?: QueuedJob[]; // every queued job, in line (with a queued or running one for this day)
}
/** A queued benchmark job as the day view lists it: its place (1: next), what it measures, whether it is this day's. */
export interface QueuedJob { job: string; position: number; what: string; day: boolean; deferred?: string }
/** A solved part's time (the main solution, the code now): its benchmark median, else its fastest correct dev run. */
export interface PartTime {
  day: number; part: number; ns: number; source?: "bench" | "run"; canonical?: boolean;
  older_method?: boolean; // a benchmark of an older protocol: °
  timing?: "harness"; // ns is the solve call alone (aoc's timing harness), not the process
}
export interface BoxStats {
  n: number; min: number; q1: number; median: number; q3: number; max: number; total: number;
  timing?: "harness" | "mixed"; // harness: all solve times; mixed: solve and process times together (not one measure); absent: all process
}
/** GET /api/year: stars and runtime statistics for a year. */
export interface YearOverview {
  year: number; days: number; stars: number; stars_max: number;
  times: PartTime[]; untimed: PartTime[]; benchmarked: number;
  part1: BoxStats | null; part2: BoxStats | null; all: BoxStats | null; slowest: PartTime | null;
  solves: Solve[]; rank_why?: string; // solve times per star; why there is no leaderboard rank
  // Commits per day from git (null: no git repo); solved parts without a solution commit; the repo has no commits.
  commits: CommitStatus[] | null; uncommitted: number; unborn?: boolean;
  // Per day (index day-1): the main solution's executor ("" no code), and its recorded runs.
  langs: string[]; runs: number[];
  stale?: number; // parts a stale re-bench would measure (aoc bench -stale)
  not_current?: number; // solved parts without a current benchmark (stale, left out, never benchmarked): the header's "N not current"
}
/** GET /api/bench/stale: what a stale re-bench would measure (aoc bench -stale), and what it leaves out and why. */
export interface StaleUnit { day: number; part: number; solution?: string; reasons: ("shared" | "input" | "older")[]; why: string; measurements: number; redo?: string[] }
// anyway: [a] (aoc bench -stale -all) benchmarks it anyway, with these measurements.
export interface StaleExcluded { day: number; part: number; solution?: string; code: string; why: string; anyway?: boolean; measurements?: number; redo?: string[] }
export interface StaleView {
  year: number; units: StaleUnit[]; excluded: StaleExcluded[]; unknown: number; days: number[];
  measurements: number; parts: number; word: string; summary: string; estimate: number; // seconds
  // What is not current; the -all job ([a]): the stale parts plus the left-out ones benched anyway.
  not_current?: number; anyway?: number; anyway_measurements?: number; all_days?: number[];
  all_parts?: number; all_summary?: string; all_estimate?: number;
  older?: boolean; commit?: boolean;
}
/** One measured version of your code (aoc bench DAY), newest first. */
export interface BenchVersion {
  solution: string; part: number; code: string; commit?: string; dirty?: boolean;
  code_hash?: string; // the day's code it measured: of the code now when it is DayView.code_hash (absent: older results)
  median_ns?: number; lo_ns?: number; hi_ns?: number; runs: number;
  timing?: "harness" | "process"; wall_median_ns?: number; // harness: the times are the solve call alone; wall_median_ns the process's
  timing_note?: string; // timing process: the harness was asked for, and why it was not used
  verdict: string; reason?: string; canonical: boolean; team?: boolean; personal: boolean; at: string;
  nondeterministic?: boolean; differs?: string; // its runs printed different answers ("7291 ×8 · 7290 ×5"): times unreliable
  older_method?: boolean; // measured by an older benchmark protocol (each warmup in its own VM): not comparable; the next b measures it again
}
export interface CommandResult {
  code: number; stdout: string; stderr: string; args: string[]; took_ns: number;
  changed: boolean; busy?: boolean; cancelled?: boolean;
}
/** One line of a streamed command (POST /api/command with stream: true). */
export interface StreamEvent {
  stdout?: string; stderr?: string;
  confirm?: { prompt: string; nonce: string };
  done?: CommandResult; // its stdout/stderr: only what was not streamed
}
/** How a running command reaches the page: output as it is written, and
 * confirmations it waits on (answered false when there is no onConfirm). */
export interface CommandHandlers {
  onOutput?: (stdout: string, stderr: string) => void;
  /** Each piece as it arrives, instead of onOutput's growing whole: nothing
   * is kept here, and the result's stdout/stderr are only what was not streamed. */
  onChunk?: (stdout: string, stderr: string) => void;
  onConfirm?: (prompt: string) => Promise<boolean>;
}

/** Splits buffered NDJSON into complete events and the unfinished rest. */
export function splitEvents(buf: string): [StreamEvent[], string] {
  const lines = buf.split("\n");
  const rest = lines.pop() ?? "";
  return [lines.filter((l) => l.trim() !== "").map((l) => JSON.parse(l) as StreamEvent), rest];
}
/** A suggestion; complete: its line runs as it is (enter may run it when highlighted). */
export interface Completion { text: string; help: string; complete?: boolean }
/** Self-update state (GET /api/update). */
export interface UpdateInfo {
  version: string; current: string; release: boolean; mode: "auto" | "notify" | "off";
  latest: string; checked_at: string; available: boolean; major: boolean; error?: string;
  waiting?: string; restart?: string; can_restart: boolean; windows: string[] | null;
}

/** Team view (GET /api/team): whatever is known, every gap explicit. */
export interface SyncState {
  state?: "ok" | "no_access" | "offline" | "error"; error?: string;
  attempt_at?: string; synced_at?: string; head?: string;
}
export interface BenchPart {
  part: number; inputs: number; correct: number; verdict: Verdict; median_ns?: number;
  /** Range of the raw samples without the single fastest and slowest run (derived, not stored). */
  min_ns?: number; max_ns?: number; runs?: number;
}
export interface BenchCell { day: number; commit: string; solution?: string; at: string; canonical: boolean; bench?: string; parts: BenchPart[] }
export interface TeamMember {
  handle: string; name: string; aoc_id?: number; repo?: string;
  board: "on" | "no_id" | "absent" | "no_snapshot";
  stars: number; local_score: number; day_stars?: number[]; bench?: BenchCell[];
}
export interface TeamOther { aoc_id: number; name: string; stars: number; day_stars: number[] }
export interface TeamView {
  configured: boolean; url?: string; sync: SyncState; has_data: boolean; stale: boolean;
  name?: string; year: number; days: number; unlocked: number; problems?: string[];
  need_update?: string; time_limit_ns?: number; attested: boolean;
  board?: { id: string; fetched_at: string };
  members: TeamMember[]; others?: TeamOther[];
  /** machines: null from daemons before the never-null fix (no bench/ directory). */
  bench?: { machine: string; machines: string[] | null };
  syncing: boolean; interval_ns: number;
}

/** Benchmarks (GET /api/bench). */
export interface BenchSummary {
  entries: number; cached: number; ran: number; verdicts?: Record<string, number>;
  skipped?: string[]; commit?: string; pushed?: boolean; bench?: string;
  broken?: string[]; // a stale re-bench: parts failing after a shared-code change
}
export interface BenchJob {
  id: string; created: string; trigger: "manual" | "timer" | "commit"; year: number;
  members?: string[]; days?: number[]; force?: boolean;
  started?: string; finished?: string; deferred?: string; error?: string; summary?: BenchSummary;
}
/** The answer to a benchmark request: the job that does it, its place (0: running), and the note to show ("queued (#2)", "already queued (#1)", "already running"). */
export interface BenchRequested extends BenchJob { position: number; duplicate?: boolean; note?: string }
export interface BenchView {
  configured: boolean; machine: string; gate_ok: boolean; gate?: string; vm?: string;
  worker: boolean; note?: string; log: string[];
  queued: BenchJob[]; running: BenchJob[]; done: BenchJob[];
}

/** A setting, as `aoc setup` edits it (internal/cli/settings_web.go). */
export interface SettingOption { Value: string; Label: string; Help: string }
export interface Setting {
  key: string; section: string; title: string; help: string;
  kind: "text" | "choice" | "bool" | "secret"; options?: SettingOption[];
  value: string; display: string; status?: string; cliOnly?: boolean;
}
export interface SettingsPage { fields: Setting[]; profile: string }
export interface SettingsResult { level: "ok" | "warn" | "info"; text: string }
export interface SettingsSaved { results: SettingsResult[] | null; error?: string; restarting?: boolean; settings: SettingsPage }

/** The gateway's rate limiting state (GET /api/gateway). */
export interface GatewayInfo {
  cookie: string; error?: string; auth_rejected_at?: string; fetch_queue: number;
  status?: {
    min_interval_ns: number; leaderboard_interval_ns: number; last_request?: string; next_allowed?: string;
    pending: number; current?: string; test_mode: boolean;
  };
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
  yearOverview(): Promise<YearOverview> { return this.call(`/api/year${this.q()}`); }
  day(day: number): Promise<DayView> { return this.call(`/api/day/${day}${this.q()}`); }
  /** The submit box's preview of an answer; run: the run it was taken from (absent: typed). */
  preview(day: number, part: number, answer: string, run?: string): Promise<Preview> {
    const q = new URLSearchParams({ part: String(part), answer });
    if (run) q.set("run", run);
    if (this.year) q.set("year", String(this.year));
    return this.call(`/api/day/${day}/preview?${q}`);
  }
  /** The commit dialog's plan (nothing is committed). */
  commitPlan(day: number, o: { part: number; type: string; solution: string; note: string; lib: string; exclude: string[] }): Promise<CommitPlan> {
    const q = new URLSearchParams({ part: String(o.part), type: o.type, solution: o.solution === "main" ? "" : o.solution, note: o.note, lib: o.lib, exclude: o.exclude.join(",") });
    if (this.year) q.set("year", String(this.year));
    return this.call(`/api/day/${day}/commit?${q}`);
  }
  /** The catch-up's plan, aoc commit -all (nothing is committed). */
  catchUpPlan(o: { lib: string; exclude: string[] }): Promise<CommitPlan> {
    const q = new URLSearchParams({ lib: o.lib, exclude: o.exclude.join(",") });
    if (this.year) q.set("year", String(this.year));
    return this.call(`/api/commit/all?${q}`);
  }
  runFiles(day: number, id: string): Promise<RunFiles> {
    return this.call(`/api/day/${day}/runs/${encodeURIComponent(id)}/files${this.q()}`);
  }
  /** Starts (or reuses) go tool pprof / trace's web UI on the host for one of a profile run's files; its loopback URL. */
  runTool(day: number, id: string, tool: ProfileTool): Promise<{ url: string; reused: boolean }> {
    return this.call(`/api/day/${day}/runs/${encodeURIComponent(id)}/tool${this.q()}`, { method: "POST", body: JSON.stringify({ tool }) });
  }
  async runFile(day: number, id: string, name: string): Promise<string> {
    const sep = this.year ? "&" : "?";
    const res = await fetch(`/api/day/${day}/runs/${encodeURIComponent(id)}/file${this.q()}${sep}name=${encodeURIComponent(name)}`, {
      headers: { "X-AOC-Token": this.token },
    });
    if (!res.ok) throw new ApiError((await res.json().catch(() => ({ error: res.statusText }))).error ?? res.statusText);
    return res.text();
  }
  async runOutput(day: number, id: string): Promise<Chunk[]> {
    const r = await this.call<{ chunks: Chunk[] }>(`/api/day/${day}/runs/${encodeURIComponent(id)}/output${this.q()}`);
    return r.chunks;
  }
  /** A recording read in pages (outview.ts): one view's index, a page of it, a search in it. */
  runOutputIndex(day: number, id: string, view: OutputView): Promise<PageIndex> {
    return this.call(this.outputPath(day, id, { view }));
  }
  runOutputPage(day: number, id: string, view: OutputView, page: number, v: string): Promise<{ page: number; first: number; text: string }> {
    return this.call(this.outputPath(day, id, { view, page: String(page), v }));
  }
  async runOutputSearch(day: number, id: string, view: OutputView, q: string, from: number, prev: boolean, v: string): Promise<number> {
    const p: Record<string, string> = { view, search: q, from: String(from), v };
    if (prev) p.dir = "prev";
    return (await this.call<{ line: number }>(this.outputPath(day, id, p))).line;
  }
  private outputPath(day: number, id: string, p: Record<string, string>): string {
    const q = new URLSearchParams(p);
    if (this.year) q.set("year", String(this.year));
    return `/api/day/${day}/runs/${encodeURIComponent(id)}/output?${q}`;
  }
  /** Runs a command line, streaming its output to h as it is written. */
  async command(line: string, h: CommandHandlers = {}): Promise<CommandResult> {
    const res = await fetch("/api/command", {
      method: "POST",
      headers: { "X-AOC-Token": this.token, "Content-Type": "application/json" },
      body: JSON.stringify({ line, stream: true }),
    });
    if (!res.ok || !res.body) {
      const body = await res.json().catch(() => ({ error: res.statusText }));
      throw new ApiError((body as { error?: string }).error ?? res.statusText);
    }
    const reader = res.body.getReader();
    const dec = new TextDecoder();
    let buf = "", out = "", err = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) throw new ApiError("the command's output ended early; it may still be running");
      let events: StreamEvent[];
      [events, buf] = splitEvents(buf + dec.decode(value, { stream: true }));
      for (const ev of events) {
        if ((ev.stdout || ev.stderr) && h.onChunk) h.onChunk(ev.stdout ?? "", ev.stderr ?? "");
        else if (ev.stdout || ev.stderr) {
          out += ev.stdout ?? "";
          err += ev.stderr ?? "";
          h.onOutput?.(out, err);
        }
        if (ev.confirm) {
          const yes = h.onConfirm ? await h.onConfirm(ev.confirm.prompt) : false;
          // A late answer (timed out, cancelled) shows in the command's output.
          await this.call("/api/command/answer", { method: "POST", body: JSON.stringify({ nonce: ev.confirm.nonce, yes }) }).catch(() => undefined);
        }
        if (ev.done) return { ...ev.done, stdout: out + ev.done.stdout, stderr: err + ev.done.stderr };
      }
    }
  }
  addSample(day: number, part: number, input: string, answer: string, params?: Record<string, string>): Promise<{ id: string; short: string }> {
    return this.call(`/api/day/${day}/samples${this.q()}`, { method: "POST", body: JSON.stringify({ part, input, answer, params }) });
  }
  /** Edits a sample's text and answers ("": none for that part); new text is a new sample (replaced). params, when given, are each part's params (replacing what they were). */
  editSample(day: number, id: string, input: string, p1: string, p2: string, params?: { p1: Record<string, string>; p2: Record<string, string> }): Promise<{ id: string; short: string; replaced: boolean }> {
    return this.call(`/api/day/${day}/inputs/${encodeURIComponent(id)}/edit${this.q()}`, { method: "POST", body: JSON.stringify({ input, p1, p2, params }) });
  }
  /** An entry for the drawer: lines [from, from + n), with the stats unless stats is false. */
  input(day: number, id: string, from: number, n: number, stats = true): Promise<InputDetail> {
    const q = new URLSearchParams({ from: String(from), n: String(n) });
    if (!stats) q.set("stats", "0");
    if (this.year) q.set("year", String(this.year));
    return this.call(`/api/day/${day}/inputs/${encodeURIComponent(id)}?${q}`);
  }
  /** The whole input.txt ([copy]). */
  async inputRaw(day: number, id: string): Promise<string> {
    const res = await fetch(`/api/day/${day}/inputs/${encodeURIComponent(id)}/raw${this.q()}`, { headers: { "X-AOC-Token": this.token } });
    if (!res.ok) throw new ApiError((await res.json().catch(() => ({ error: res.statusText }))).error ?? res.statusText);
    return res.text();
  }
  /** Sets an entry's label and owner (answers.toml). */
  inputNames(day: number, id: string, label: string, owner: string): Promise<InputEntry> {
    return this.call(`/api/day/${day}/inputs/${encodeURIComponent(id)}/names${this.q()}`, { method: "POST", body: JSON.stringify({ label, owner }) });
  }
  update(): Promise<UpdateInfo> { return this.call("/api/update"); }
  updateCheck(): Promise<UpdateInfo> { return this.call("/api/update/check", { method: "POST" }); }
  updateApply(major: boolean): Promise<UpdateInfo> {
    return this.call("/api/update/apply", { method: "POST", body: JSON.stringify({ major }) });
  }
  daemonUnlock(): Promise<unknown> { return this.call("/api/daemon/unlock", { method: "POST" }); }
  restart(): Promise<{ restarting: boolean }> { return this.call("/api/restart", { method: "POST" }); }
  team(): Promise<TeamView> { return this.call(`/api/team${this.q()}`); }
  teamSync(): Promise<TeamView> { return this.call(`/api/team/sync${this.q()}`, { method: "POST" }); }
  bench(): Promise<BenchView> { return this.call(`/api/bench${this.q()}`); }
  benchJob(members: string[], days: number[], force: boolean): Promise<BenchRequested> {
    return this.call(`/api/bench/jobs${this.q()}`, { method: "POST", body: JSON.stringify({ members, days, force }) });
  }
  /** Benchmarks your own code (the profile's repo) for one day: part 1, 2, or 0 for both (one job). */
  benchMine(day: number, part: number, solution: string, force = false): Promise<BenchRequested> {
    return this.call(`/api/bench/jobs${this.q()}`, { method: "POST", body: JSON.stringify({ mine: true, days: [day], part, solution, force }) });
  }
  /** What a stale re-bench would measure (nothing is queued); commit: the commit dialog's offer (days with uncommitted own code left out). */
  staleBench(older: boolean, commit = false): Promise<StaleView> {
    const q = new URLSearchParams({ older: older ? "1" : "0", commit: commit ? "1" : "0" });
    if (this.year) q.set("year", String(this.year));
    return this.call(`/api/bench/stale?${q}`);
  }
  /** Queues the stale re-bench: one job over every day (aoc bench -stale); all: the left-out parts that are solved too (-all, [a]). */
  benchStale(older: boolean, commit = false, all = false): Promise<BenchRequested> {
    return this.call(`/api/bench/jobs${this.q()}`, { method: "POST", body: JSON.stringify({ mine: true, stale: true, older, commit, all }) });
  }
  benchCancel(id: string): Promise<{ cancelled: boolean }> {
    return this.call(`/api/bench/jobs/${encodeURIComponent(id)}/cancel`, { method: "POST" });
  }
  /** Turns the day's watcher on (with these settings, mode: the dashboard's switch) or off. */
  watch(day: number, on: boolean, part: number, solution: string, samplesOnly: boolean, mode = "auto"): Promise<{ watch: WatchStatus | null }> {
    return this.call(`/api/watch${this.q()}`, {
      method: "POST", body: JSON.stringify({ day, part, solution: solution === "main" ? "" : solution, samples_only: samplesOnly, mode: mode === "auto" ? "" : mode, on }),
    });
  }
  /** Reports a key press, click or scroll on an unlocked day: it starts the day (solve times; the first start wins). */
  start(day: number): Promise<{ recorded: boolean; start?: DayStart }> {
    return this.call(`/api/day/${day}/start${this.q()}`, { method: "POST" });
  }
  /** Cancels the daemon's code before unlock for a day (that day only). */
  skipCode(day: number): Promise<{ skipped: boolean }> {
    return this.call(`/api/day/${day}/code/skip${this.q()}`, { method: "POST" });
  }
  fetchDay(day: number): Promise<{ state: string }> {
    return this.call(`/api/day/${day}/fetch${this.q()}`, { method: "POST" });
  }
  gateway(): Promise<GatewayInfo> { return this.call("/api/gateway"); }
  settings(): Promise<SettingsPage> { return this.call("/api/settings"); }
  saveSettings(values: Record<string, string>): Promise<SettingsSaved> {
    return this.call("/api/settings", { method: "PUT", body: JSON.stringify({ values }) });
  }
  cancel(): Promise<{ cancelled: boolean; args?: string[] }> {
    return this.call("/api/cancel", { method: "POST" });
  }
  async complete(line: string, day?: number): Promise<Completion[]> {
    const r = await this.call<{ items: Completion[] }>(`/api/complete?line=${encodeURIComponent(line)}${day ? `&day=${day}` : ""}`);
    return r.items;
  }
  /**
   * Live updates, one stream per browser shared by its dashboard tabs; see
   * sharedstream.ts (sharing) and eventstream.ts (replacing a dead stream).
   */
  events(onChange: (day: number, kind: string) => void): () => void {
    let hub = hubs.get(this.token);
    if (!hub) {
      hub = browserHub(this.token);
      hubs.set(this.token, hub);
    }
    return hub.subscribe(onChange);
  }
}

// One hub per session token: a full daemon restart changes the token, and
// tabs of the old and the new session must not share a stream.
const hubs = new Map<string, EventHub>();

function browserHub(token: string): EventHub {
  const locks = typeof navigator !== "undefined" ? navigator.locks : undefined;
  return eventHub({
    name: `aoc-events ${token}`, // Web Locks and BroadcastChannel are per origin already
    open: () => new EventSource(`/api/events?token=${token}`),
    now: () => Date.now(),
    setInterval: (f, ms) => window.setInterval(f, ms),
    clearInterval: (t) => window.clearInterval(t as number),
    setTimeout: (f, ms) => window.setTimeout(f, ms),
    clearTimeout: (t) => window.clearTimeout(t as number),
    log: (m) => console.info(m),
    onVisible: (f) => {
      const h = () => { if (document.visibilityState === "visible") f(); };
      document.addEventListener("visibilitychange", h);
      return () => document.removeEventListener("visibilitychange", h);
    },
    locks: locks && typeof locks.request === "function"
      ? { request: (n, opts, cb) => locks.request(n, opts, () => cb()) }
      : null,
    channel: typeof BroadcastChannel === "function"
      ? (n, onMessage) => {
          const bc = new BroadcastChannel(n);
          bc.onmessage = (e) => onMessage(e.data);
          return { post: (m) => bc.postMessage(m), close: () => bc.close() };
        }
      : null,
    random: Math.random,
  });
}
