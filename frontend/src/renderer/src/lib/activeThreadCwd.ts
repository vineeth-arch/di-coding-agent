// The working directory of the thread currently on screen, published by
// ThreadView so app-level code (the Claude config bridge) can find .claude/.
let cwd: string | undefined

export const setActiveThreadCwd = (next: string | undefined): void => {
  cwd = next
}

export const getActiveThreadCwd = (): string | null => cwd ?? null
