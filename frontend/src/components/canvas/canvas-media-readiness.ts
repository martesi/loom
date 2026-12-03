interface VisibleObserver {
  observer: IntersectionObserver
  targets: Map<Element, () => void>
}

const visibleObservers = new WeakMap<Element, VisibleObserver>()

export function observeUntilVisible(
  target: Element,
  root: Element,
  onVisible: () => void
) {
  if (typeof IntersectionObserver === 'undefined') {
    onVisible()
    return () => {}
  }

  let observation = visibleObservers.get(root)
  if (!observation) {
    const targets = new Map<Element, () => void>()
    const observer = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (!entry.isIntersecting) continue
          const callback = targets.get(entry.target)
          if (!callback) continue
          targets.delete(entry.target)
          observer.unobserve(entry.target)
          callback()
        }
        if (!targets.size) {
          observer.disconnect()
          visibleObservers.delete(root)
        }
      },
      { root }
    )
    observation = { observer, targets }
    visibleObservers.set(root, observation)
  }
  observation.targets.set(target, onVisible)
  observation.observer.observe(target)

  return () => {
    const current = visibleObservers.get(root)
    if (!current) return
    current.targets.delete(target)
    current.observer.unobserve(target)
    if (!current.targets.size) {
      current.observer.disconnect()
      visibleObservers.delete(root)
    }
  }
}

export function isCanvasMediaReady(
  dataMediaReady: unknown,
  hasEnteredViewport: boolean
) {
  return dataMediaReady !== false && hasEnteredViewport
}
