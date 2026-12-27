// Records raw ACP traffic from the bundled claude-agent-acp so parity tests
// replay what Claude Code really sends. Run: bun scripts/record-claude-parity.ts [scenario...]
// Output: backend/internal/acp/testdata/claude-parity/<scenario>.jsonl (session/update params,
// same shape as testdata/claude-subagents) and <scenario>.requests.jsonl (agent->client requests).
// ponytail: answers permission requests with the first allow_always option, else allow_once.
import { spawn } from 'node:child_process'
import { mkdtempSync, writeFileSync, readFileSync, mkdirSync, appendFileSync, rmSync } from 'node:fs'
import { tmpdir, homedir } from 'node:os'
import { join, dirname } from 'node:path'

const home = homedir()
const version = process.env.CLAUDE_ADAPTER_VERSION ?? '0.107.0-jaz.1'
const adapterDir = join(home, `.dicoding/acp/managed/adapters/claude/${version}/darwin-arm64`)
const outDir = join(dirname(import.meta.dir), 'backend/internal/acp/testdata/claude-parity')

type Step = { mode?: string; prompt: string }
const scenarios: Record<string, Step[]> = {
  plan: [{ mode: 'plan', prompt: 'Plan how to add a greet(name) function to app.js that returns "hi " + name. Keep the plan to three bullet points, then call ExitPlanMode.' }],
  'edit-permission': [{ prompt: 'Create hello.txt containing exactly "hi". Then edit app.js to add `export const x = 1` at the end. Then run `ls` with Bash. Reply "done".' }],
  'background-bash': [{ prompt: 'Use Bash with run_in_background=true to run `sleep 2 && echo bg-finished`. Then wait for it and read its output with the task output tool. Reply with the output only.' }],
  compact: [{ prompt: 'Reply with the word ready.' }, { prompt: '/compact' }],
}

const redact = (s: string) =>
  s.replace(/(sk-ant-[A-Za-z0-9_-]{8})[A-Za-z0-9_-]+/g, '$1…').replaceAll(home, '/home/user')

async function record(name: string, steps: Step[]) {
  const cwd = mkdtempSync(join(tmpdir(), `parity-${name}-`))
  writeFileSync(join(cwd, 'app.js'), 'export function main() {\n  return 1\n}\n')
  const child = spawn(join(adapterDir, 'claude-agent-acp'), [], {
    cwd,
    env: {
      ...process.env,
      CLAUDE_CONFIG_DIR: join(home, '.dicoding/acp/claude'),
      ANTHROPIC_CONFIG_DIR: join(home, '.dicoding/acp/claude/anthropic'),
      CLAUDE_CODE_EXECUTABLE: join(adapterDir, 'claude'),
    },
    stdio: ['pipe', 'pipe', 'inherit'],
  })
  mkdirSync(outDir, { recursive: true })
  const updates = join(outDir, `${name}.jsonl`)
  const requests = join(outDir, `${name}.requests.jsonl`)
  writeFileSync(updates, '')
  writeFileSync(requests, '')
  let nextId = 1
  const pending = new Map<number, (v: any) => void>()
  const send = (msg: object) => child.stdin.write(JSON.stringify({ jsonrpc: '2.0', ...msg }) + '\n')
  const call = (method: string, params: object) =>
    new Promise<any>((resolve, reject) => {
      const id = nextId++
      pending.set(id, (m) => (m.error ? reject(new Error(`${method}: ${JSON.stringify(m.error)}`)) : resolve(m.result)))
      send({ id, method, params })
    })

  let buf = ''
  child.stdout.on('data', (chunk) => {
    buf += chunk
    let i
    while ((i = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, i).trim()
      buf = buf.slice(i + 1)
      if (!line) continue
      const msg = JSON.parse(line)
      if (msg.id !== undefined && !msg.method) {
        pending.get(msg.id)?.(msg)
        pending.delete(msg.id)
      } else if (msg.method === 'session/update') {
        appendFileSync(updates, redact(JSON.stringify(msg.params)) + '\n')
      } else if (msg.method) {
        appendFileSync(requests, redact(JSON.stringify({ method: msg.method, params: msg.params })) + '\n')
        if (msg.id !== undefined) send({ id: msg.id, ...answer(msg, cwd) })
      }
    }
  })

  try {
    await call('initialize', {
      protocolVersion: 1,
      clientInfo: { name: 'jaz', title: 'Jaz', version: '0.1.0' },
      clientCapabilities: {
        _meta: {
          'jaz.dev/turnContext': true,
          'jaz.dev/assistant': true,
          'terminal-auth': true,
          terminal_output_delta: true,
          jetbrains: { air: { version: 1, capabilities: ['asyncTasks', 'recommendedValue', 'sessionFailure'] } },
          'jaz.dev/widget': { version: 1 },
        },
        fs: { readTextFile: true, writeTextFile: true },
        elicitation: { form: {} },
      },
    })
    const session = await call('session/new', { cwd, mcpServers: [] })
    for (const step of steps) {
      if (step.mode) await call('session/set_mode', { sessionId: session.sessionId, modeId: step.mode })
      const result = await call('session/prompt', { sessionId: session.sessionId, prompt: [{ type: 'text', text: step.prompt }] })
      appendFileSync(requests, JSON.stringify({ method: 'session/prompt:result', params: result }) + '\n')
    }
  } finally {
    child.kill()
    rmSync(cwd, { recursive: true, force: true })
  }
  console.log(`recorded ${name}`)
}

function answer(msg: any, cwd: string): object {
  const p = msg.params ?? {}
  switch (msg.method) {
    case 'session/request_permission': {
      const opts: any[] = p.options ?? []
      const pick = opts.find((o) => o.kind === 'allow_always') ?? opts.find((o) => o.kind === 'allow_once') ?? opts[0]
      return { result: { outcome: { outcome: 'selected', optionId: pick?.optionId } } }
    }
    case 'fs/read_text_file':
      return { result: { content: readFileSync(p.path, 'utf8') } }
    case 'fs/write_text_file':
      if (!p.path.startsWith(cwd)) return { error: { code: -32602, message: 'outside cwd' } }
      writeFileSync(p.path, p.content)
      return { result: {} }
    default:
      return { error: { code: -32601, message: `recorder: unhandled ${msg.method}` } }
  }
}

const wanted = process.argv.slice(2)
for (const [name, steps] of Object.entries(scenarios)) {
  if (wanted.length && !wanted.includes(name)) continue
  await record(name, steps)
}
