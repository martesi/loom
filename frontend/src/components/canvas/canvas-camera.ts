import type { Viewport } from '@xyflow/react'

interface CameraClock {
  now(): number
  request(callback: (time: number) => void): number
  cancel(id: number): void
}

interface CameraDependencies {
  read(): Viewport
  /** Apply immediately, without a library-owned animation. */
  apply(viewport: Viewport): unknown
  persist(viewport: Viewport): Promise<void>
  report(error: unknown): void
  clock: CameraClock
}

/** Owns programmatic camera intent and serializes persistence of accepted views. */
export function createCanvasCamera(deps: CameraDependencies) {
  let revision = 0
  let frame: number | null = null
  let finishAnimation: ((completed: boolean) => void) | null = null
  let disposed = false
  let pending: Viewport | null = null
  let saving = false
  let failed = false
  let visible = deps.read()
  let drainWaiters: Array<() => void> = []
  let active: number | null = null
  let intentError: { revision: number; error: unknown } | null = null
  const recoveryWaiters = new Set<() => void>()

  function notifyRecovery() {
    for (const notify of recoveryWaiters) notify()
  }

  function begin(intent: number) {
    active = intent
    notifyRecovery()
  }
  function complete(
    intent: number,
    error: { error: unknown } | null = null,
    valid = false
  ) {
    if (active !== intent) return
    if (error) intentError = { revision: intent, error: error.error }
    else if (valid && intentError && intent > intentError.revision)
      intentError = null
    active = null
    notifyRecovery()
  }
  function observeStartup(
    onReady: () => void,
    onFailure: (error: unknown) => void,
    signal: AbortSignal
  ) {
    let failedRevision = -1
    const check = () => {
      if (signal.aborted || disposed) {
        recoveryWaiters.delete(check)
        signal.removeEventListener('abort', check)
        return
      }
      if (intentError && intentError.revision !== failedRevision) {
        failedRevision = intentError.revision
        onFailure(intentError.error)
      }
      if (active !== null || intentError) return
      recoveryWaiters.delete(check)
      signal.removeEventListener('abort', check)
      onReady()
    }
    recoveryWaiters.add(check)
    signal.addEventListener('abort', check, { once: true })
    check()
  }
  function apply(viewport: Viewport) {
    return new Promise<unknown>((resolve) => resolve(deps.apply(viewport)))
  }

  function resolveDrains() {
    if (saving || (!failed && pending)) return
    const waiters = drainWaiters
    drainWaiters = []
    for (const resolve of waiters) resolve()
  }

  function flush() {
    if (saving || failed || !pending) return
    const viewport = pending
    pending = null
    saving = true
    void deps
      .persist(viewport)
      .catch((error) => {
        failed = true
        pending = null
        deps.report(error)
      })
      .finally(() => {
        saving = false
        flush()
        resolveDrains()
      })
  }

  function save(viewport: Viewport) {
    pending = { ...viewport }
    flush()
  }

  function interrupt() {
    active = null
    revision++
    // A queued write is no longer authoritative once a new intent arrives.
    // An in-flight write cannot be recalled; flush serializes any later write
    // after it completes.
    pending = null
    if (frame !== null) deps.clock.cancel(frame)
    frame = null
    finishAnimation?.(false)
    finishAnimation = null
    return revision
  }

  function move(
    resolveTarget: () => Promise<Viewport>,
    duration = 0
  ): Promise<boolean> {
    if (disposed) return Promise.resolve(false)
    const intent = interrupt()
    begin(intent)
    return moveIntent(intent, resolveTarget, duration).then(
      (result) => {
        complete(intent, null, result)
        return result
      },
      (error) => {
        complete(intent, { error })
        throw error
      }
    )
  }
  async function moveIntent(
    intent: number,
    resolveTarget: () => Promise<Viewport>,
    duration: number
  ): Promise<boolean> {
    const target = await resolveTarget()
    if (disposed || intent !== revision) return false
    const start = visible
    if (duration <= 0) {
      visible = target
      await apply(target)
      if (disposed || intent !== revision) return false
      save(target)
      return true
    }
    const started = deps.clock.now()
    const applications: Promise<{ error: unknown } | null>[] = []
    return new Promise<boolean>((resolve, reject) => {
      finishAnimation = resolve
      function tick(time: number) {
        if (disposed || intent !== revision) {
          resolve(false)
          return
        }
        const progress = Math.max(0, Math.min(1, (time - started) / duration))
        const eased = 1 - (1 - progress) ** 3
        const viewport = {
          x: start.x + (target.x - start.x) * eased,
          y: start.y + (target.y - start.y) * eased,
          zoom: start.zoom + (target.zoom - start.zoom) * eased,
        }
        visible = viewport
        applications.push(
          apply(viewport).then(
            () => null,
            (error) => ({ error })
          )
        )
        if (progress === 1) {
          frame = null
          finishAnimation = null
          void Promise.all(applications).then((errors) => {
            const error = errors.find((item) => item !== null)
            if (error) {
              reject(error.error)
              return
            }
            if (disposed || intent !== revision) {
              resolve(false)
              return
            }
            save(viewport)
            resolve(true)
          })
        } else frame = deps.clock.request(tick)
      }
      frame = deps.clock.request(tick)
    })
  }

  function updateGesture(intent: number, viewport: Viewport) {
    if (disposed) return false
    if (intent !== revision) {
      void apply(visible).catch(deps.report)
      return false
    }
    visible = viewport
    return true
  }

  return {
    move,
    activate() {
      disposed = false
    },
    version: () => revision,
    observeStartup,
    reserve() {
      const intent = interrupt()
      begin(intent)
      return intent
    },
    releaseReservation(intent: number) {
      complete(intent)
    },
    drain() {
      if (!saving && (!pending || failed)) return Promise.resolve()
      return new Promise<void>((resolve) => {
        drainWaiters.push(resolve)
      })
    },
    async restore(viewport: Viewport) {
      if (disposed) return
      const intent = interrupt()
      begin(intent)
      visible = viewport
      await apply(viewport).then(
        () => complete(intent, null, true),
        (error) => {
          complete(intent, { error })
          throw error
        }
      )
    },
    beginGesture() {
      const intent = interrupt()
      begin(intent)
      return intent
    },
    updateGesture,
    endGesture(intent: number, viewport: Viewport) {
      if (!updateGesture(intent, viewport)) return
      save(viewport)
      complete(intent, null, true)
    },
    /** User input supersedes an animation and persists the visible camera. */
    accept(viewport: Viewport) {
      if (disposed) return
      const intent = interrupt()
      visible = viewport
      save(viewport)
      if (intentError && intent > intentError.revision) intentError = null
      notifyRecovery()
    },
    dispose() {
      disposed = true
      active = null
      revision++
      if (frame !== null) deps.clock.cancel(frame)
      frame = null
      finishAnimation?.(false)
      finishAnimation = null
      notifyRecovery()
    },
  }
}
