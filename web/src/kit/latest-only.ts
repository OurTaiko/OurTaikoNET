/**
 * Runs one task at a time where each task sends the whole of what is wanted: while one runs only
 * the newest of those asked for since waits, and the ones between are never sent.
 */
export function latestOnly() {
  let tail: Promise<unknown> = Promise.resolve()
  let newest = 0
  return {
    /**
     * True once `task` is done and nothing newer was asked for; false when something newer takes
     * its place, which also makes up for its failure. Rejects when the newest fails.
     */
    run(task: () => Promise<unknown>): Promise<boolean> {
      const turn = ++newest
      const mine = tail.then(async () => {
        if (turn !== newest) return false
        try {
          await task()
        } catch (error) {
          if (turn === newest) throw error
        }
        return turn === newest
      })
      tail = mine.catch(() => {})
      return mine
    },
    /** Once everything asked for so far is done or has failed. */
    settled: () => tail,
  }
}
