import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { LogOut, Plus } from 'lucide-react'
import { api, type Listing } from '../api'
import { useAuth } from '../auth'
import { Grid } from '../components/ListingCard'

export default function MyListings() {
  const { user, signOut } = useAuth()
  const navigate = useNavigate()
  const [items, setItems] = useState<Listing[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    api
      .myListings()
      .then((p) => setItems(p.items))
      .catch((e) => setError(e.message))
  }, [])

  const selling = items?.filter((i) => i.status === 'available').length ?? 0
  const sold = items ? items.length - selling : 0

  return (
    <>
      <div className="page-head">
        <div>
          <h1>ของที่ฉันขาย</h1>
          {items && items.length > 0 && (
            <p className="muted">
              กำลังขาย {selling} ชิ้น ขายแล้ว {sold} ชิ้น
            </p>
          )}
        </div>
        <Link to="/sell" className="btn btn-primary">
          <Plus size={18} aria-hidden /> ลงขาย
        </Link>
      </div>
      {error && <p className="error" role="alert">{error}</p>}
      {items?.length === 0 ? (
        <div className="empty">
          <h2>ยังไม่ได้ลงขายอะไรเลย</h2>
          <p>ถ่ายรูป ตั้งราคา แล้วลงขายได้ในไม่ถึงนาที</p>
          <Link to="/sell" className="btn btn-primary">ลงขายชิ้นแรก</Link>
        </div>
      ) : (
        <Grid items={items ?? undefined} loading={items === null && !error} />
      )}

      <div className="account">
        <span className="muted">เข้าสู่ระบบเป็น {user?.displayName} ({user?.email})</span>
        <button
          className="btn btn-secondary"
          onClick={() => {
            signOut()
            navigate('/')
          }}
        >
          <LogOut size={16} aria-hidden /> ออกจากระบบ
        </button>
      </div>
    </>
  )
}
