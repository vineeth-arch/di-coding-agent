/** Runs async jobs one after another; a failed job does not block the next. */
export function createSerialQueue() {
  let tail: Promise<unknown> = Promise.resolve()
  return {
    run<T>(job: () => Promise<T>): Promise<T> {
      const result = tail.then(job, job)
      tail = result.catch(() => undefined)
      return result
    },
  }
}

/** Hands out request ids so a slow, older response can be recognised and dropped. */
export function createRequestGuard() {
  let latest = 0
  return {
    next: () => ++latest,
    isCurrent: (id: number) => id === latest,
  }
}
