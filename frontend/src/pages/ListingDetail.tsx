import { useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { ChevronLeft, Clock, Pencil, Trash2 } from 'lucide-react'
import { api, baht, categories, timeAgo, type Listing } from '../api'
import { useAuth } from '../auth'
import { useToast } from '../toast'
import { useConfirm } from '../confirm'
import { ConditionTag, ItemImage } from '../components/ListingCard'

export default function ListingDetail() {
  const id = Number(useParams().id)
  const { user } = useAuth()
  const notify = useToast()
  const confirm = useConfirm()
  const navigate = useNavigate()
  const location = useLocation()
  const [item, setItem] = useState<Listing | null>(null)
  const [loadError, setLoadError] = useState('')
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  const [sent, setSent] = useState(false)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    api.listing(id).then(setItem).catch((e) => setLoadError(e.status === 404 ? 'ไม่พบสินค้านี้ อาจถูกลบหรือขายไปแล้ว' : e.message))
  }, [id])

  if (loadError)
    return (
      <div className="empty">
        <h1>{loadError}</h1>
        <Link to="/" className="btn btn-primary">กลับไปดูของอื่น</Link>
      </div>
    )
  if (!item) return <DetailSkeleton />

  const isOwner = user?.id === item.sellerId
  const sold = item.status === 'sold'

  async function buy() {
    setBusy(true)
    setError('')
    try {
      await api.buy(id, message)
      setSent(true)
      notify('ส่งคำขอซื้อแล้ว')
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function remove() {
    const ok = await confirm({
      title: 'ลบประกาศนี้?',
      message: `“${item!.title}” จะหายจากหน้าเว็บ และกู้คืนไม่ได้`,
      confirmLabel: 'ลบประกาศ',
      danger: true,
    })
    if (!ok) return
    try {
      await api.deleteListing(id)
      notify('ลบประกาศแล้ว')
      navigate('/me/listings')
    } catch (e) {
      setError((e as Error).message)
    }
  }

  return (
    <>
      <nav className="crumbs" aria-label="ตำแหน่ง">
        <button className="link crumbs-back" onClick={() => (window.history.length > 1 ? navigate(-1) : navigate('/'))}>
          <ChevronLeft size={18} aria-hidden />
          กลับ
        </button>
        <Link to="/">หน้าแรก</Link>
        <span aria-hidden>/</span>
        <Link to={`/?category=${item.category}`}>{categories[item.category]}</Link>
      </nav>

      <div className="detail">
        <div className={`detail-photo ${item.imageUrl ? '' : 'detail-photo-empty'} ${sold ? 'card-sold' : ''}`}>
          <ItemImage src={item.imageUrl} alt={item.title} category={item.category} />
          {sold && <span className="sold-badge sold-badge-lg">ขายแล้ว</span>}
        </div>

        <div className="detail-side">
          <h1 className="detail-title">{item.title}</h1>
          <p className="price price-lg">{baht(item.price)}</p>
          <p className="detail-facts">
            <ConditionTag value={item.condition} />
            <span className="muted">
              <Clock size={15} aria-hidden /> ลงขาย {timeAgo(item.createdAt)}
            </span>
          </p>

          <div className="seller">
            <span className="avatar" aria-hidden>{item.sellerName.slice(0, 1).toUpperCase()}</span>
            <div>
              <p className="seller-name">{item.sellerName}</p>
              <p className="muted small">ผู้ขาย</p>
            </div>
          </div>

          <section className="buybox" aria-label="ซื้อสินค้านี้">
            {sold ? (
              <>
                <p className="buybox-title">สินค้านี้ขายไปแล้ว</p>
                <Link to={`/?category=${item.category}`} className="btn btn-secondary btn-block">
                  ดูของอื่นใน{categories[item.category]}
                </Link>
              </>
            ) : isOwner ? (
              <>
                <p className="buybox-title">นี่คือประกาศของคุณ</p>
                <div className="row">
                  <Link to={`/listing/${id}/edit`} className="btn btn-secondary grow">
                    <Pencil size={16} aria-hidden /> แก้ไข
                  </Link>
                  <button className="btn btn-danger grow" onClick={remove}>
                    <Trash2 size={16} aria-hidden /> ลบประกาศ
                  </button>
                </div>
                <Link to="/orders" className="link small">ดูคำขอซื้อของคุณ</Link>
              </>
            ) : sent ? (
              <div className="sent">
                <p className="buybox-title">ส่งคำขอซื้อแล้ว</p>
                <p className="small">เมื่อผู้ขายตอบรับ อีเมลของผู้ขายจะขึ้นที่หน้าคำขอซื้อ ให้ทักไปนัดรับได้เลย</p>
                <Link to="/orders" className="btn btn-secondary btn-block">ดูสถานะคำขอ</Link>
              </div>
            ) : !user ? (
              <>
                <p className="buybox-title">สนใจชิ้นนี้?</p>
                <Link to={`/login?next=${encodeURIComponent(location.pathname)}`} className="btn btn-primary btn-block btn-lg">
                  เข้าสู่ระบบเพื่อขอซื้อ
                </Link>
                <p className="muted small center">
                  ยังไม่มีบัญชี? <Link to={`/register?next=${encodeURIComponent(location.pathname)}`}>สมัครฟรี</Link>
                </p>
              </>
            ) : (
              <>
                <label className="field">
                  <span>ข้อความถึงผู้ขาย <span className="muted">(ไม่บังคับ)</span></span>
                  <textarea
                    rows={3}
                    maxLength={500}
                    value={message}
                    onChange={(e) => setMessage(e.target.value)}
                    placeholder="เช่น สะดวกนัดรับที่ BTS สยาม วันเสาร์"
                  />
                </label>
                <button className="btn btn-primary btn-block btn-lg" onClick={buy} disabled={busy}>
                  {busy ? 'กำลังส่ง…' : 'ส่งคำขอซื้อ'}
                </button>
              </>
            )}
            {error && <p className="error" role="alert">{error}</p>}
          </section>

          {!sold && !isOwner && !sent && (
            <ol className="steps">
              <li>ส่งคำขอซื้อพร้อมข้อความถึงผู้ขาย</li>
              <li>ผู้ขายตอบรับ แล้วคุณจะเห็นอีเมลติดต่อ</li>
              <li>นัดรับของและจ่ายเงินกันเอง</li>
            </ol>
          )}
        </div>

        <section className="detail-desc">
          <h2>รายละเอียด</h2>
          {item.description ? <p className="description">{item.description}</p> : <p className="muted">ผู้ขายไม่ได้ใส่รายละเอียด</p>}
        </section>
      </div>
    </>
  )
}

function DetailSkeleton() {
  return (
    <div className="detail" aria-busy>
      <div className="detail-photo shimmer" />
      <div className="detail-side">
        <div className="line shimmer" style={{ width: '80%', height: 28 }} />
        <div className="line shimmer" style={{ width: '35%', height: 32 }} />
        <div className="line shimmer" style={{ width: '50%' }} />
      </div>
    </div>
  )
}
