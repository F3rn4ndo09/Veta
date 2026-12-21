// Thin brand line at the top of the window while API requests run in the
// background (spec v0.3.0 §6). It waits 150 ms before showing, so fast
// requests never flash it, and stays until the last request ends.
import { useEffect, useState } from 'react'
import { subscribeInflight } from '../api'

const SHOW_AFTER_MS = 150

export function TopProgress() {
  const [visible, setVisible] = useState(false)

  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const unsubscribe = subscribeInflight((n) => {
      if (n > 0) {
        if (timer === undefined) timer = setTimeout(() => setVisible(true), SHOW_AFTER_MS)
        return
      }
      clearTimeout(timer)
      timer = undefined
      setVisible(false)
    })
    return () => {
      clearTimeout(timer)
      unsubscribe()
    }
  }, [])

  if (!visible) return null
  return <div role="progressbar" aria-label="Actualizando" className="progress-bar" />
}
