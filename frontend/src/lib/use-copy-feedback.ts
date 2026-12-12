import { useEffect, useRef, useState } from "react"

export function useCopyFeedback(write: (text: string) => Promise<boolean>) {
  const attempt = useRef(0)
  const [receipt, setReceipt] = useState(0)

  useEffect(() => () => { attempt.current++ }, [])
  useEffect(() => {
    if (!receipt) return
    const timer = setTimeout(() => {
      if (attempt.current === receipt) setReceipt(0)
    }, 1200)
    return () => clearTimeout(timer)
  }, [receipt])

  const copy = async (text: string) => {
    const current = ++attempt.current
    setReceipt(0)
    if (await write(text) && attempt.current === current) setReceipt(current)
  }
  return { copied: receipt !== 0, copy }
}
