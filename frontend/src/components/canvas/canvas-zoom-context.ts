import { createContext, useCallback, useRef, useState } from 'react'

export const CanvasZoomContext = createContext(1)

export function useCanvasZoom(initialZoom = 1) {
  const currentZoom = useRef(initialZoom)
  const [zoom, setZoom] = useState(initialZoom)
  const updateZoom = useCallback((nextZoom: number) => {
    if (currentZoom.current === nextZoom) return
    currentZoom.current = nextZoom
    setZoom(nextZoom)
  }, [])
  return { zoom, updateZoom }
}
