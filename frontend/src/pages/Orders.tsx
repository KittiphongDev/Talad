import { useCallback, useEffect, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Mail, MessageCircle } from 'lucide-react'
import { api, baht, ORDERS_CHANGED, orderStatus, timeAgo, type Order } from '../api'
import { useToast } from '../toast'
import { useConfirm, type ConfirmOptions } from '../confirm'
import { ItemImage } from '../components/ListingCard'
import Chat from '../components/Chat'
import { useAuth } from '../auth'

type Tab = 'incoming' | 'outgoing'

const doneText = { accept: 'ตกลงขายแล้ว ทักผู้ซื้อทางอีเมลได้เลย', reject: 'ปฏิเสธคำขอแล้ว', cancel: 'ยกเลิกคำขอแล้ว' }

export default function Orders() {
  const [params, setParams] = useSearchParams()
  const tab: Tab = params.get('tab') === 'outgoing' ? 'outgoing' : 'incoming'
  const [orders, setOrders] = useState<Order[] | null>(null)
  const [counts, setCounts] = useState<Record<Tab, number | null>>({ incoming: null, outgoing: null })
  const [error, setError] = useState('')
  const [busyId, setBusyId] = useState<number | null>(null)
  const notify = useToast()
  const confirm = useConfirm()
  const { user } = useAuth()
  const [chatWith, setChatWith] = useState<Order | null>(null)

  const load = useCallback(() => {
    setError('')
    Promise.all([api.incoming(), api.outgoing()])
      .then(([inc, out]) => {
        setCounts({ incoming: inc.filter((o) => o.status === 'pending').length, outgoing: out.filter((o) => o.status === 'pending').length })
        setOrders(tab === 'incoming' ? inc : out)
      })
      .catch((e) => setError(e.message))
  }, [tab])

  useEffect(() => {
    setOrders(null)
    load()
  }, [load])

  async function act(o: Order, action: 'accept' | 'reject' | 'cancel') {
    const question: Record<typeof action, ConfirmOptions> = {
      accept: {
        title: `ตกลงขายให้ ${o.buyerName}?`,
        message: `“${o.listingTitle}” จะถูกปิดเป็นขายแล้ว และคำขออื่นของชิ้นนี้จะถูกปฏิเสธอัตโนมัติ`,
        confirmLabel: 'ตกลงขาย',
      },
      reject: {
        title: `ปฏิเสธคำขอของ ${o.buyerName}?`,
        message: 'ผู้ซื้อจะเห็นว่าถูกปฏิเสธ และเปลี่ยนใจภายหลังไม่ได้',
        confirmLabel: 'ปฏิเสธคำขอ',
        danger: true,
      },
      cancel: {
        title: 'ยกเลิกคำขอซื้อนี้?',
        message: `คำขอซื้อ “${o.listingTitle}” จะถูกยกเลิก ถ้ายังสนใจต้องส่งคำขอใหม่`,
        confirmLabel: 'ยกเลิกคำขอ',
        cancelLabel: 'ไม่ยกเลิก',
        danger: true,
      },
    }
    if (!(await confirm(question[action]))) return
    setBusyId(o.id)
    try {
      await api.orderAction(o.id, action)
      notify(doneText[action])
      window.dispatchEvent(new Event(ORDERS_CHANGED))
      load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusyId(null)
    }
  }

  const tabButton = (t: Tab, label: string) => (
    <button role="tab" aria-selected={tab === t} className={tab === t ? 'tab tab-on' : 'tab'} onClick={() => setParams(t === 'incoming' ? {} : { tab: t })}>
      {label}
      {counts[t] ? <span className="badge badge-soft">{counts[t]}</span> : null}
    </button>
  )

  return (
    <>
      <h1>คำขอซื้อ</h1>
      <div className="tabs" role="tablist">
        {tabButton('incoming', 'มีคนขอซื้อของฉัน')}
        {tabButton('outgoing', 'ที่ฉันขอซื้อ')}
      </div>
      {error && <p className="error" role="alert">{error}</p>}

      {orders === null && !error && (
        <ul className="orders" aria-busy>
          {[0, 1].map((i) => (
            <li key={i} className="order">
              <div className="order-thumb shimmer" />
              <div className="order-main">
                <div className="line shimmer" style={{ width: '50%' }} />
                <div className="line shimmer" style={{ width: '30%' }} />
              </div>
            </li>
          ))}
        </ul>
      )}

      {orders?.length === 0 &&
        (tab === 'incoming' ? (
          <div className="empty">
            <h2>ยังไม่มีใครขอซื้อ</h2>
            <p>เมื่อมีคนกดขอซื้อของที่คุณลงขาย คำขอจะมาอยู่ที่นี่ให้คุณตอบรับหรือปฏิเสธ</p>
            <Link to="/sell" className="btn btn-primary">ลงขายของเพิ่ม</Link>
          </div>
        ) : (
          <div className="empty">
            <h2>คุณยังไม่ได้ขอซื้ออะไร</h2>
            <p>เปิดดูของที่สนใจ แล้วกด “ส่งคำขอซื้อ” สถานะจะขึ้นที่หน้านี้</p>
            <Link to="/" className="btn btn-primary">เลือกดูของ</Link>
          </div>
        ))}

      <ul className="orders">
        {orders?.map((o) => (
          <li key={o.id} className="order">
            <Link to={`/listing/${o.listingId}`} className="order-thumb" tabIndex={-1} aria-hidden>
              <ItemImage src={o.listingImage} alt="" thumb />
            </Link>
            <div className="order-main">
              <div className="order-top">
                <Link to={`/listing/${o.listingId}`} className="order-title">{o.listingTitle}</Link>
                <span className={`status status-${o.status}`}>{orderStatus[o.status]}</span>
              </div>
              <p className="order-meta">
                <span className="price">{baht(o.listingPrice)}</span>
                <span>{tab === 'incoming' ? `${o.buyerName} ขอซื้อ` : `ผู้ขาย ${o.sellerName}`}</span>
                <span className="muted">{timeAgo(o.createdAt)}</span>
              </p>
              {o.message && <p className="order-msg">“{o.message}”</p>}
              {o.contact && (
                <a className="contact" href={`mailto:${o.contact}`}>
                  <Mail size={16} aria-hidden />
                  ติดต่อ{tab === 'incoming' ? 'ผู้ซื้อ' : 'ผู้ขาย'}: {o.contact}
                </a>
              )}
              {o.status === 'accepted' && (
                <p className="hint">
                  {tab === 'incoming'
                    ? 'ส่งอีเมลนัดวันและที่รับของได้เลย ประกาศนี้ถูกปิดเป็น “ขายแล้ว” ให้อัตโนมัติ'
                    : 'ผู้ขายตอบรับแล้ว ส่งอีเมลไปนัดวันและที่รับของได้เลย'}
                </p>
              )}
              <div className="order-actions">
                {o.status === 'pending' &&
                  (tab === 'incoming' ? (
                    <>
                      <button className="btn btn-primary" disabled={busyId === o.id} onClick={() => act(o, 'accept')}>
                        ตกลงขาย
                      </button>
                      <button className="btn btn-secondary" disabled={busyId === o.id} onClick={() => act(o, 'reject')}>
                        ปฏิเสธ
                      </button>
                    </>
                  ) : (
                    <button className="btn btn-secondary" disabled={busyId === o.id} onClick={() => act(o, 'cancel')}>
                      ยกเลิกคำขอ
                    </button>
                  ))}
                <button className="btn btn-secondary" onClick={() => setChatWith(o)}>
                  <MessageCircle size={18} aria-hidden />
                  แชท
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>
      {chatWith && user && <Chat order={chatWith} me={user.id} onClose={() => setChatWith(null)} />}
    </>
  )
}
