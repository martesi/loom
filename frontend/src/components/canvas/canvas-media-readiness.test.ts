import { afterEach, expect, it } from 'bun:test'
import {
  isCanvasMediaReady,
  observeUntilVisible,
} from './canvas-media-readiness'

const originalObserver = Object.getOwnPropertyDescriptor(
  globalThis,
  'IntersectionObserver'
)

afterEach(() => {
  if (originalObserver)
    Object.defineProperty(globalThis, 'IntersectionObserver', originalObserver)
  else Reflect.deleteProperty(globalThis, 'IntersectionObserver')
})

it('defers media until intersection and keeps the startup media gate', () => {
  let notify: IntersectionObserverCallback = () => {}
  const observed = new Set<Element>()
  class FakeObserver {
    constructor(callback: IntersectionObserverCallback) {
      notify = callback
    }
    observe(target: Element) {
      observed.add(target)
    }
    unobserve(target: Element) {
      observed.delete(target)
    }
    disconnect() {}
    takeRecords() {
      return []
    }
    root = null
    rootMargin = '0px'
    thresholds = [0]
  }
  Object.defineProperty(globalThis, 'IntersectionObserver', {
    configurable: true,
    value: FakeObserver,
  })
  const root = document.createElement('div')
  const target = document.createElement('div')
  let entered = false
  observeUntilVisible(target, root, () => {
    entered = true
  })
  expect(observed.has(target)).toBe(true)
  expect(isCanvasMediaReady(true, entered)).toBe(false)
  notify(
    [{ target, isIntersecting: true } as IntersectionObserverEntry],
    {} as IntersectionObserver
  )
  expect(entered).toBe(true)
  expect(isCanvasMediaReady(true, entered)).toBe(true)
  expect(isCanvasMediaReady(false, entered)).toBe(false)
})

it('treats nodes as visible when IntersectionObserver is unavailable', () => {
  Reflect.deleteProperty(globalThis, 'IntersectionObserver')
  let entered = false
  const cleanup = observeUntilVisible(
    document.createElement('div'),
    document.createElement('div'),
    () => {
      entered = true
    }
  )
  expect(entered).toBe(true)
  expect(isCanvasMediaReady(true, entered)).toBe(true)
  cleanup()
})
