// Each list ends with the name the tool had in transcripts saved before the rename.
const named = (name: string | undefined, tools: string[]) =>
  !!name && tools.some((tool) => name === tool || name === `mcp_jaztools_${tool}`)

export const isArtifactToolName = (name?: string) => named(name, ['show_artifact', 'visualise_show_widget'])

export const isHiddenToolName = (name?: string) => named(name, ['artifact_guide', 'visualise_read_me'])

const ASKS = ['AskUserQuestion', 'request_user_input', 'ask_user', 'ExitPlanMode', 'exit_plan_mode']

// Saved tool blocks carry no status, only their result text.
function failedResult(output: unknown): boolean {
  if (typeof output !== 'string') {
    const result = output as { status?: unknown; is_error?: unknown; isError?: unknown } | null | undefined
    return result?.status === 'error' || result?.status === 'failed' || result?.is_error === true || result?.isError === true
  }
  if (!output.startsWith('{')) return /^\s*(error|failed)\b/i.test(output)
  try {
    return failedResult(JSON.parse(output))
  } catch {
    return false
  }
}

/** Rows zen view never hides: failures, questions and plan approvals. */
export function isAlwaysShownCall(call: { tool_name?: string; title?: string; kind?: string; status?: string; raw_output?: unknown }): boolean {
  return (
    call.status === 'failed' ||
    call.status === 'error' ||
    call.kind === 'switch_mode' ||
    named(call.tool_name, ASKS) ||
    named(call.title, ASKS) ||
    failedResult(call.raw_output)
  )
}
