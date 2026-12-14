import { useEffect, useRef, useState } from 'react'
import { Send, X } from 'lucide-react'
import { api, getToken, type ChatMessage, type Order } from '../api'

type Link = 'connecting' | 'live' | 'polling'

const timeOf = (iso: string) => new Date(iso).toLocaleTimeString('th-TH', { hour: '2-digit', minute: '2-digit' })

/**
 * Chat between the buyer and the seller of one purchase request.
 *
 * Messages arrive over a WebSocket. If it drops, it reconnects and asks only for what
 * came after the last message it has. If it can't connect at all (some networks
 * block WebSockets), it falls back to asking the server every few seconds.
 */
export default function Chat({ order, me, onClose }: { order: Order; me: number; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const list = useRef<HTMLOListElement>(null)
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [link, setLink] = useState<Link>('connecting')
  const [draft, setDraft] = useState('')
  const [error, setError] = useState('')
  const socket = useRef<WebSocket | null>(null)
  const lastId = useRef(0)

  const other = me === order.buyerId ? order.sellerName : order.buyerName

  // Keep messages unique and in order: the same one can come from the history,
  // the socket and a send response.
  const add = (incoming: ChatMessage[]) => {
    if (incoming.length === 0) return
    setMessages((prev) => {
      const byId = new Map(prev.map((m) => [m.id, m]))
      for (const m of incoming) byId.set(m.id, m)
      const next = [...byId.values()].sort((a, b) => a.id - b.id)
      lastId.current = next[next.length - 1].id
      return next
    })
  }

  useEffect(() => {
    dialog.current?.showModal()
    let closed = false
    let failures = 0
    let retry: ReturnType<typeof setTimeout> | undefined
    let poll: ReturnType<typeof setInterval> | undefined

    const startPolling = () => {
      setLink('polling')
      poll = setInterval(() => {
        api.messages(order.id, lastId.current).then(add).catch(() => {})
      }, 4000)
    }

    const connect = () => {
      const token = getToken()
      if (!token || closed) return
      const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
      const ws = new WebSocket(`${proto}//${location.host}/api/orders/${order.id}/ws?after=${lastId.current}`, ['talad', token])
      socket.current = ws
      ws.onopen = () => {
        failures = 0
        setLink('live')
      }
      ws.onmessage = (e) => add([JSON.parse(e.data) as ChatMessage])
      ws.onclose = () => {
        if (closed) return
        socket.current = null
        failures++
        if (failures >= 3) return startPolling()
        setLink('connecting')
        retry = setTimeout(connect, 1000 * 2 ** failures)
      }
    }

    api
      .messages(order.id, 0)
      .then(add)
      .catch((e) => setError(e.message))
      .finally(connect)

    return () => {
      closed = true
      clearTimeout(retry)
      clearInterval(poll)
      socket.current?.close()
    }
  }, [order.id])

  useEffect(() => {
    list.current?.lastElementChild?.scrollIntoView({ block: 'end' })
  }, [messages])

  const send = async () => {
    const body = draft.trim()
    if (!body) return
    setDraft('')
    setError('')
    const ws = socket.current
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ body }))
      return
    }
    try {
      add([await api.sendMessage(order.id, body)])
    } catch (e) {
      setDraft(body)
      setError((e as Error).message)
    }
  }

  return (
    <dialog ref={dialog} className="dialog chat" onClose={onClose} aria-label={`แชทกับ ${other}`}>
      <header className="chat-head">
        <div>
          <strong>{other}</strong>
          <p className="muted small">{order.listingTitle}</p>
        </div>
        <span className={`chat-link chat-link-${link}`}>
          {link === 'live' ? 'ออนไลน์' : link === 'polling' ? 'อัปเดตทุก 4 วินาที' : 'กำลังเชื่อมต่อ…'}
        </span>
        <button className="chat-close" onClick={() => dialog.current?.close()} aria-label="ปิดแชท">
          <X size={20} />
        </button>
      </header>

      <ol className="chat-list" ref={list} aria-live="polite">
        {messages.length === 0 && <li className="chat-empty muted">ยังไม่มีข้อความ ทักไปนัดวันรับของได้เลย</li>}
        {messages.map((m) => (
          <li key={m.id} className={`bubble ${m.senderId === me ? 'bubble-me' : ''}`}>
            <p>{m.body}</p>
            <time dateTime={m.createdAt}>{timeOf(m.createdAt)}</time>
          </li>
        ))}
      </ol>

      {error && <p className="error chat-error">{error}</p>}
      <form
        className="chat-form"
        onSubmit={(e) => {
          e.preventDefault()
          send()
        }}
      >
        <textarea
          rows={1}
          maxLength={1000}
          placeholder="พิมพ์ข้อความ…"
          aria-label="ข้อความ"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
              e.preventDefault()
              send()
            }
          }}
        />
        <button className="btn btn-primary" disabled={!draft.trim()} aria-label="ส่ง">
          <Send size={18} />
        </button>
      </form>
    </dialog>
  )
}
