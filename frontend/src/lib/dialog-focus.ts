import { type MutableRefObject, useEffect, useRef } from 'react'

function restoreFocusToTarget(
  closedByUserRef: MutableRefObject<boolean>,
  returnFocusRef: MutableRefObject<HTMLElement | null>
) {
  if (!closedByUserRef.current) return
  const target = returnFocusRef.current
  if (!target) return
  queueMicrotask(() => {
    if (
      target.isConnected &&
      (document.activeElement === document.body ||
        document.activeElement === null)
    ) {
      target.focus()
    }
  })
}

/** Restores focus to a persistent opener when a controlled modal closes without pointer outside-dismissal. */
export function useDialogReturnFocus(
  open: boolean,
  returnFocusTo: HTMLElement | null = null
) {
  const wasOpenRef = useRef(false)
  const closedByUserRef = useRef(false)
  const returnFocusRef = useRef<HTMLElement | null>(open ? returnFocusTo : null)
  if (open && (!wasOpenRef.current || returnFocusTo !== null)) {
    returnFocusRef.current = returnFocusTo
  }
  wasOpenRef.current = open

  useEffect(() => {
    if (open) {
      closedByUserRef.current = false
      return undefined
    }
    restoreFocusToTarget(closedByUserRef, returnFocusRef)
  }, [open])

  useEffect(
    () => () => restoreFocusToTarget(closedByUserRef, returnFocusRef),
    []
  )

  const target = returnFocusTo ?? returnFocusRef.current
  return {
    markClosed: (reason?: string) => {
      closedByUserRef.current = reason !== 'outside-press'
    },
    finalFocus: target ? () => (target.isConnected ? target : true) : undefined,
  }
}
