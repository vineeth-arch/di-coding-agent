#!/usr/bin/env node
// Runs this repository's own checks and reads what changed since the base branch.
// Read only: it never edits, commits, pushes or deploys. No packages needed (Node 18+).
// It stops npx from downloading a missing tool, so a check never installs anything.
//
//   node .claude/skills/release-check/scripts/release-check.mjs [options]
//     --quick        only the checks marked "quick"
//     --changes      only read the changes, run no checks
//     --only a,b     only these checks, by name
//     --base <ref>   compare with this instead of the base branch in checks.json
//
// Exit code: 0 ready, 1 something failed or must be fixed, 2 nothing failed but
// something could not run, 64 wrong options or settings.

import console from "node:console";
import process from "node:process";
import { Buffer } from "node:buffer";
import { clearTimeout, setTimeout } from "node:timers";
import { spawn, spawnSync } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, statSync, createWriteStream } from "node:fs";
import { tmpdir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const BIG_FILE = 2 * 1024 * 1024;

function stop(message) {
  console.error(`release-check: ${message}`);
  process.exit(64);
}

// ------------------------------------------------------------------ options
const options = { quick: false, changes: false, only: null, base: null };
const args = process.argv.slice(2);
while (args.length) {
  const arg = args.shift();
  if (arg === "--quick") options.quick = true;
  else if (arg === "--changes") options.changes = true;
  else if (arg === "--only" && args[0]) options.only = args.shift().split(",").map((s) => s.trim());
  else if (arg === "--base" && args[0]) options.base = args.shift();
  else if (arg === "--help" || arg === "-h") {
    console.log(readFileSync(fileURLToPath(import.meta.url), "utf8").split("\n").slice(1, 14).map((l) => l.replace(/^\/\/ ?/, "")).join("\n"));
    process.exit(0);
  } else stop(`I don't know the option "${arg}". Try --help.`);
}

// --------------------------------------------------------------------- git
const git = (...a) => spawnSync("git", a, { cwd: root ?? here, encoding: "utf8", maxBuffer: 256 * 1024 * 1024 });
var root; // set below; git() is used once before it is known
const top = git("rev-parse", "--show-toplevel");
if (top.status !== 0) stop("this folder is not inside a Git repository.");
root = top.stdout.trim();
const ok = (...a) => git(...a).status === 0;
const out = (...a) => git(...a).stdout;

// ---------------------------------------------------------------- settings
const settingsFile = join(here, "..", "checks.json");
let settings;
try {
  settings = JSON.parse(readFileSync(settingsFile, "utf8"));
} catch (error) {
  stop(`could not read ${settingsFile}: ${error.message}`);
}
const checks = settings.checks ?? [];
for (const check of checks) {
  if (!check.name || !check.run) stop(`every check in checks.json needs "name" and "run".`);
}
if (options.only) {
  const unknown = options.only.filter((name) => !checks.some((c) => c.name === name));
  if (unknown.length) stop(`no check called ${unknown.join(", ")}. There is: ${checks.map((c) => c.name).join(", ")}.`);
}

const baseName = options.base ?? settings.base ?? "main";
const base = [`origin/${baseName}`, baseName].find((ref) => ok("rev-parse", "--verify", "--quiet", `${ref}^{commit}`));
if (!base) stop(`there is no branch called "${baseName}" to compare with.`);

// ----------------------------------------------------------------- secrets
// Only the kind of secret and its place are ever printed, never the value.
const SECRETS = [
  ["a private key", /-----BEGIN [A-Z ]*PRIVATE KEY-----/],
  ["an Anthropic key", /\bsk-ant-[\w-]{20,}/],
  ["an OpenAI key", /\bsk-(?:proj-)?[A-Za-z0-9_-]{32,}/],
  ["a Stripe or Razorpay live key", /\b(?:sk|rk|rzp)_live_[A-Za-z0-9]{10,}/],
  ["a Resend key", /\bre_[A-Za-z0-9]{8,}_[A-Za-z0-9]{16,}/],
  ["a Supabase secret key", /\bsb_secret_[\w-]{20,}/],
  ["a GitHub token", /\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_\w{40,})/],
  ["a Google key", /\bAIza[\w-]{35}\b/],
  ["an AWS key", /\b(?:AKIA|ASIA)[0-9A-Z]{16}\b/],
  ["a Slack token", /\bxox[abprs]-[\w-]{10,}/],
  ["a database address with its password", /\b(?:postgres(?:ql)?|mysql|mongodb(?:\+srv)?|redis):\/\/[^\s:/@"'`]+:(?!postgres@|password@|\$|<|\*|\[)[^\s@"'`]{6,}@(?!localhost|127\.0\.0\.1)/],
];
const TOKEN = /\beyJ[\w-]{10,}\.(eyJ[\w-]{10,})\.[\w-]{10,}/g;

function secretsIn(line) {
  const found = SECRETS.filter(([, pattern]) => pattern.test(line)).map(([name]) => name);
  for (const [, payload] of line.matchAll(TOKEN)) {
    let role = "";
    try { role = JSON.parse(Buffer.from(payload, "base64url").toString()).role; } catch { /* not a token */ }
    if (role === "service_role") found.push("a Supabase service role key");
    else if (role !== "anon") found.push("a signed token");
  }
  return found;
}
function redact(text) {
  let clean = text.replace(TOKEN, "[hidden]");
  for (const [, pattern] of SECRETS) clean = clean.replace(new RegExp(pattern.source, "g"), "[hidden]");
  return clean;
}

// ------------------------------------------------------------- file patterns
const glob = (pattern) =>
  new RegExp("^" + pattern.split(/(\*\*\/|\*\*|\*)/).map((part) =>
    part === "**/" ? "(?:.*/)?" : part === "**" ? ".*" : part === "*" ? "[^/]*" : part.replace(/[.+?^${}()|[\]\\]/g, "\\$&")).join("") + "$");
const matches = (path, patterns = []) => patterns.some((p) => glob(p).test(path));

// ---------------------------------------------------------------- changes
function readChanges() {
  const from = out("merge-base", base, "HEAD").trim();
  if (!from) stop(`this branch and ${base} share no history here. Run: git fetch --unshallow`);
  const files = new Map(); // path -> { status, added: [[line, text]] }
  const names = out("-c", "core.quotepath=off", "diff", "--name-status", "--no-renames", "-z", from).split("\0");
  for (let i = 0; i + 1 < names.length; i += 2) files.set(names[i + 1], { status: names[i], added: [] });

  let path = null, line = 0;
  for (const text of out("-c", "core.quotepath=off", "diff", "-U0", "--no-renames", "--no-color", "--no-ext-diff", "--src-prefix=a/", "--dst-prefix=b/", from).split("\n")) {
    if (text.startsWith("diff --git ")) path = null;
    else if (path === null && text.startsWith("+++ ")) path = text === "+++ /dev/null" ? undefined : text.slice(6).replace(/\t$/, "");
    else if (text.startsWith("@@ ")) line = Number(/\+(\d+)/.exec(text)[1]);
    else if (path && text.startsWith("+")) files.get(path)?.added.push([line++, text.slice(1)]);
  }
  for (const name of out("ls-files", "--others", "--exclude-standard", "-z").split("\0").filter(Boolean)) {
    const full = join(root, name);
    let added = [];
    try {
      if (statSync(full).size <= BIG_FILE) {
        const body = readFileSync(full);
        if (!body.includes(0)) added = body.toString("utf8").split("\n").map((l, i) => [i + 1, l]);
      }
    } catch { /* a broken link, or gone since */ }
    files.set(name, { status: "A", added, untracked: true });
  }
  return files;
}

function inspect(files) {
  const mustFix = [], look = [], before = [];
  const quiet = (path) => matches(path, settings.ignore);
  const isTest = (path) => /(^|\/)(tests?|__tests__|e2e|fixtures)\/|\.(test|spec)\.|_test\.|(^|\/)test_/.test(path);
  const live = [...files].filter(([, f]) => f.status !== "D");

  for (const [path, file] of live) {
    if (/(^|\/)\.env(\.|$)/.test(path) && !/\.(example|sample|template)$/.test(path)) mustFix.push(`${path} holds private settings and is not ignored by Git.`);
    if (quiet(path)) continue;
    try {
      const size = statSync(join(root, path)).size;
      if (size > BIG_FILE) look.push(`${path} is ${(size / 1048576).toFixed(1)} MB. Git keeps it for good.`);
    } catch { /* deleted in the working folder */ }
    for (const [line, text] of file.added) {
      for (const kind of secretsIn(text)) (isTest(path) ? look : mustFix).push(`${path}:${line} looks like ${kind}${isTest(path) ? " in a test. Make sure it is made up." : "."}`);
      if (/^(<{7}|>{7}) /.test(text)) mustFix.push(`${path}:${line} still has a merge conflict mark.`);
      if (isTest(path) && /\b(?:describe|it|test)\.only\(/.test(text)) mustFix.push(`${path}:${line} runs one test and skips the rest (.only).`);
      if (isTest(path) && /\b(?:describe|it|test)\.skip\(|@unittest\.skip|@pytest\.mark\.skip\b|\bt\.Skip\(/.test(text)) look.push(`${path}:${line} switches a test off.`);
    }
  }

  const names = new Set();
  for (const [path, file] of live) {
    if (quiet(path) || isTest(path)) continue;
    for (const [, text] of file.added) for (const m of text.matchAll(/(?:process\.env\.|import\.meta\.env\.|os\.environ(?:\.get\(|\[)["']|os\.Getenv\(")([A-Z][A-Z0-9_]{2,})/g)) names.add(m[1]);
  }
  for (const name of [...names].sort()) {
    if (!ok("grep", "-q", "-w", name, base)) before.push(`New setting ${name}: add it where the app is hosted first.`);
  }

  const database = live.filter(([path]) => matches(path, settings.databaseFiles)).map(([path]) => path);
  for (const path of database) before.push(`Database file ${path}: run it on the live database before the code that needs it.`);

  const changed = [...files.keys()];
  for (const rule of settings.reminders ?? []) {
    const hit = changed.filter((p) => matches(p, rule.when) && !matches(p, rule.except));
    if (hit.length && !changed.some((p) => matches(p, rule.unless))) look.push(`${rule.say} (${hit.slice(0, 3).join(", ")}${hit.length > 3 ? ` and ${hit.length - 3} more` : ""})`);
  }

  const kept = [".husky", ".githooks"].find((dir) => existsSync(join(root, dir)));
  const hooks = out("config", "core.hooksPath").trim();
  if (kept && !hooks.replace(/\/_$/, "").endsWith(kept)) look.push(`Git is not using the checks in ${kept}/, so they don't run on commit or push here.`);
  const behind = Number(out("rev-list", "--count", `HEAD..${base}`));
  if (behind) look.push(`This branch is ${behind} commit${behind === 1 ? "" : "s"} behind ${base}.`);
  return { mustFix, look, before };
}

// ----------------------------------------------------------------- checks
const logs = join(tmpdir(), "release-check", basename(root));
function run(check) {
  const dir = resolve(root, check.dir ?? ".");
  const missing = (check.needs ?? []).find((path) => !existsSync(join(dir, path)));
  if (missing) return Promise.resolve({ state: "BLOCKED", note: `${missing} is missing. ${check.fix ?? ""}`.trim() });
  mkdirSync(logs, { recursive: true });
  const log = join(logs, `${check.name.replace(/\W+/g, "-")}.log`);
  return new Promise((done) => {
    const started = Date.now(), file = createWriteStream(log);
    const child = spawn(check.run, { cwd: dir, shell: true, detached: true, env: { ...process.env, CI: "1", FORCE_COLOR: "0", npm_config_yes: "false", ...check.env }, stdio: ["ignore", "pipe", "pipe"] });
    let tail = "", late = false;
    const take = (data) => { file.write(data); tail = (tail + data).slice(-20000); };
    child.stdout.on("data", take);
    child.stderr.on("data", take);
    const kill = () => { try { process.kill(-child.pid, "SIGTERM"); } catch { /* already gone */ } };
    const timer = setTimeout(() => { late = true; kill(); }, (check.minutes ?? 10) * 60_000);
    process.once("SIGINT", kill);
    child.on("close", (code) => {
      clearTimeout(timer);
      process.removeListener("SIGINT", kill);
      file.end();
      const seconds = Math.round((Date.now() - started) / 1000);
      if (code === 0 && !late) return done({ state: "PASS", seconds });
      if (code !== 0 && /npx canceled due to missing packages/.test(tail)) return done({ state: "BLOCKED", note: `a tool it uses is not installed. ${check.fix ?? ""}`.trim() });
      if (check.blockedIf && code !== 0 && new RegExp(check.blockedIf).test(tail)) return done({ state: "BLOCKED", note: `something it needs is not installed or not running. ${check.fix ?? ""}`.trim() });
      if (code === 127) return done({ state: "BLOCKED", note: `its command is not installed here. ${check.fix ?? ""}`.trim() });
      const lines = redact(tail.replace(new RegExp(String.raw`\u001b\[[0-9;]*m`, "g"), "")).split("\n").filter((l) => l.trim()).slice(-12);
      done({ state: "FAIL", seconds, log, lines, note: late ? `stopped after ${check.minutes ?? 10} minutes` : `exit code ${code}` });
    });
  });
}

// ------------------------------------------------------------------ report
const files = readChanges();
const found = inspect(files);
const branch = out("branch", "--show-current").trim() || out("rev-parse", "--short", "HEAD").trim();
const added = [...files.values()].reduce((sum, f) => sum + f.added.length, 0);
console.log(`RELEASE CHECK  ${basename(root)}, ${branch} against ${base}: ${files.size} file${files.size === 1 ? "" : "s"} changed, ${added} lines added\n`);

let failed = 0, blocked = 0, left = 0, lastNote = "";
if (!options.changes) {
  console.log("Checks");
  for (const check of checks) {
    const skip = options.only ? !options.only.includes(check.name) : options.quick && !check.quick;
    if (skip) { left++; console.log(`  SKIPPED  ${check.name}`); continue; }
    const result = await run(check);
    if (result.state === "FAIL") failed++;
    if (result.state === "BLOCKED") blocked++;
    if (result.state === "BLOCKED" && result.note === lastNote) result.note = "same reason";
    else if (result.state === "BLOCKED") lastNote = result.note;
    console.log(`  ${result.state.padEnd(7)}  ${check.name}${result.seconds === undefined ? "" : `, ${result.seconds}s`}${result.note ? `: ${result.note}` : ""}`);
    for (const line of result.lines ?? []) console.log(`             ${line.slice(0, 200)}`);
    if (result.log) console.log(`             Full log: ${result.log}`);
    if (result.log && check.known) console.log(`             Already known: ${check.known}`);
  }
  console.log("");
}
const section = (title, lines) => {
  if (!lines.length) return;
  console.log(title);
  for (const line of lines.slice(0, 20)) console.log(`  - ${line}`);
  if (lines.length > 20) console.log(`  - and ${lines.length - 20} more`);
  console.log("");
};
section("Fix first", found.mustFix);
section("Look at", found.look);
section("Before it goes live", found.before);

const bad = failed + found.mustFix.length;
if (bad) console.log(`RESULT: NOT READY. ${failed} check${failed === 1 ? "" : "s"} failed, ${found.mustFix.length} thing${found.mustFix.length === 1 ? "" : "s"} to fix first.`);
else if (blocked) console.log(`RESULT: NOT PROVEN. Nothing failed, but ${blocked} check${blocked === 1 ? "" : "s"} could not run.`);
else if (options.changes) console.log("RESULT: nothing to fix in the changes. No checks were run.");
else if (left) console.log(`RESULT: no problem found so far. ${left} check${left === 1 ? " was" : "s were"} skipped, so this is not the full answer.`);
else console.log("RESULT: READY for a person to decide. Every check passed.");
if (settings.goesLive) console.log(settings.goesLive);
process.exitCode = bad ? 1 : blocked ? 2 : 0;
