import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { AlertTriangle } from 'lucide-react'

// In-page confirmation dialog for actions that can't be undone (delete, accept, reject...).
// Built on <dialog>.showModal() so focus is trapped, Esc cancels and the page behind is inert.
export type ConfirmOptions = {
  title: string
  message?: string
  confirmLabel: string
  cancelLabel?: string
  danger?: boolean
}
type Ask = (options: ConfirmOptions) => Promise<boolean>

const ConfirmContext = createContext<Ask>(async () => false)

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const [options, setOptions] = useState<ConfirmOptions | null>(null)
  const resolver = useRef<(ok: boolean) => void>(() => {})
  const dialog = useRef<HTMLDialogElement>(null)

  const ask = useCallback<Ask>((opts) => {
    setOptions(opts)
    return new Promise<boolean>((resolve) => {
      resolver.current = resolve
    })
  }, [])

  useEffect(() => {
    const d = dialog.current
    if (options && d && !d.open) d.showModal()
  }, [options])

  const close = (ok: boolean) => {
    dialog.current?.close()
    setOptions(null)
    resolver.current(ok)
  }

  return (
    <ConfirmContext.Provider value={ask}>
      {children}
      <dialog
        ref={dialog}
        className="dialog"
        aria-labelledby="confirm-title"
        aria-describedby={options?.message ? 'confirm-message' : undefined}
        onCancel={(e) => {
          e.preventDefault()
          close(false)
        }}
        onClick={(e) => {
          if (e.target === e.currentTarget) close(false) // click on the backdrop
        }}
      >
        {options && (
          <div className="dialog-body">
            {options.danger && (
              <span className="dialog-icon" aria-hidden>
                <AlertTriangle size={22} />
              </span>
            )}
            <h2 id="confirm-title">{options.title}</h2>
            {options.message && <p id="confirm-message">{options.message}</p>}
            <div className="dialog-actions">
              {/* Destructive actions start focus on the safe choice. */}
              <button className="btn btn-secondary" autoFocus={options.danger} onClick={() => close(false)}>
                {options.cancelLabel ?? 'ยกเลิก'}
              </button>
              <button className={`btn ${options.danger ? 'btn-danger-solid' : 'btn-primary'}`} autoFocus={!options.danger} onClick={() => close(true)}>
                {options.confirmLabel}
              </button>
            </div>
          </div>
        )}
      </dialog>
    </ConfirmContext.Provider>
  )
}

export const useConfirm = () => useContext(ConfirmContext)
