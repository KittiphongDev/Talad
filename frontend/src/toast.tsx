import { createContext, useCallback, useContext, useRef, useState, type ReactNode } from 'react'
import { CircleCheck, Info } from 'lucide-react'

// Short confirmations after an action ("ส่งคำขอซื้อแล้ว"). Announced to screen readers via aria-live.
type Toast = { id: number; text: string; tone: 'ok' | 'info' }
type Notify = (text: string, tone?: Toast['tone']) => void

const ToastContext = createContext<Notify>(() => {})

export function ToastProvider({ children }: { children: ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([])
  const nextId = useRef(1)

  const notify = useCallback<Notify>((text, tone = 'ok') => {
    const id = nextId.current++
    setToasts([{ id, text, tone }]) // newest replaces older ones so toasts never pile up over content
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), 3500)
  }, [])

  return (
    <ToastContext.Provider value={notify}>
      {children}
      <div className="toasts" role="status" aria-live="polite">
        {toasts.map((t) => (
          <div key={t.id} className={`toast toast-${t.tone}`}>
            {t.tone === 'ok' ? <CircleCheck size={18} aria-hidden /> : <Info size={18} aria-hidden />}
            {t.text}
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  )
}

export const useToast = () => useContext(ToastContext)
