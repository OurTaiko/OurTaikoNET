import { useEffect, useState, type RefObject } from 'react'

/**
 * Whether the element has a box: false while it, or anything around it, is `display: none`.
 *
 * A page that shows one of its sections at a time hides the others in CSS, where they stay
 * mounted. This is how such a section knows not to start what nobody can see, and to stop it
 * once it is put away.
 */
export function useDisplayed(element: RefObject<Element | null>) {
  const [displayed, setDisplayed] = useState(false)
  useEffect(() => {
    const target = element.current
    if (!target) return
    // An element without a box measures nothing, and is told of when that changes either way.
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect
      setDisplayed(width > 0 || height > 0)
    })
    observer.observe(target)
    return () => observer.disconnect()
  }, [element])
  return displayed
}
