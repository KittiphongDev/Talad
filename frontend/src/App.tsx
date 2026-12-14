import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { Link, NavLink, Navigate, Route, Routes, useLocation, useNavigate, useSearchParams } from 'react-router-dom'
import { House, Inbox, LogOut, Package, Plus, Search, UserRound, X } from 'lucide-react'
import { api, ORDERS_CHANGED } from './api'
import { useAuth } from './auth'
import Home from './pages/Home'
import ListingDetail from './pages/ListingDetail'
import ListingForm from './pages/ListingForm'
import AuthPage from './pages/AuthPage'
import MyListings from './pages/MyListings'
import Orders from './pages/Orders'

function RequireUser({ children }: { children: ReactNode }) {
  const { user, ready } = useAuth()
  const location = useLocation()
  if (!ready) return <p className="page-status">กำลังโหลด…</p>
  if (!user) return <Navigate to={`/login?next=${encodeURIComponent(location.pathname + location.search)}`} replace />
  return <>{children}</>
}

// Pending requests on the seller's own items, shown as a badge so sellers notice new buyers.
function usePendingCount() {
  const { user } = useAuth()
  const location = useLocation()
  const [count, setCount] = useState(0)
  useEffect(() => {
    if (!user) {
      setCount(0)
      return
    }
    const load = () =>
      api
        .incoming()
        .then((orders) => setCount(orders.filter((o) => o.status === 'pending').length))
        .catch(() => {})
    load()
    window.addEventListener(ORDERS_CHANGED, load)
    return () => window.removeEventListener(ORDERS_CHANGED, load)
  }, [user, location.pathname])
  return count
}

function SearchBar() {
  const navigate = useNavigate()
  const location = useLocation()
  const [params] = useSearchParams()
  const current = location.pathname === '/' ? (params.get('q') ?? '') : ''
  const [q, setQ] = useState(current)
  useEffect(() => setQ(current), [current])

  // Press "/" anywhere (outside a text field) to jump to search, as on most shopping sites.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (e.key !== '/' || e.ctrlKey || e.metaKey || t.closest('input, textarea, select, [contenteditable]')) return
      e.preventDefault()
      document.querySelector<HTMLInputElement>('.searchbar input')?.focus()
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  function submit(e: FormEvent) {
    e.preventDefault()
    const next = location.pathname === '/' ? new URLSearchParams(params) : new URLSearchParams()
    if (q.trim()) next.set('q', q.trim())
    else next.delete('q')
    next.delete('offset')
    navigate(`/?${next}`)
  }

  return (
    <form className="searchbar" role="search" onSubmit={submit}>
      <Search size={18} className="searchbar-icon" aria-hidden />
      <input
        type="search"
        aria-label="ค้นหาสินค้า"
        value={q}
        onChange={(e) => setQ(e.target.value)}
        placeholder="ค้นหา เช่น iPad, หนังสือแคลคูลัส"
      />
      {!q && <kbd className="searchbar-kbd" title="กด / เพื่อค้นหา">/</kbd>}
      {q && (
        <button type="button" className="searchbar-clear" aria-label="ล้างคำค้น" onClick={() => setQ('')}>
          <X size={16} aria-hidden />
        </button>
      )}
      <button className="searchbar-go">ค้นหา</button>
    </form>
  )
}

export default function App() {
  const { user, signOut } = useAuth()
  const navigate = useNavigate()
  const pending = usePendingCount()
  const badge = pending > 0 && <span className="badge" aria-label={`${pending} คำขอใหม่`}>{pending}</span>

  return (
    <>
      <a href="#main" className="skip">ข้ามไปที่เนื้อหา</a>
      <header className="topbar">
        <div className="topbar-inner">
          <Link to="/" className="brand">
            <Package size={22} strokeWidth={2.2} aria-hidden />
            Talad
          </Link>
          <SearchBar />
          <nav className="nav" aria-label="เมนูหลัก">
            {user ? (
              <>
                <NavLink to="/orders" className="nav-link">
                  <Inbox size={18} aria-hidden />
                  คำขอซื้อ
                  {badge}
                </NavLink>
                <NavLink to="/me/listings" className="nav-link">
                  <Package size={18} aria-hidden />
                  ของที่ฉันขาย
                </NavLink>
                <button
                  className="nav-link"
                  onClick={() => {
                    signOut()
                    navigate('/')
                  }}
                >
                  <LogOut size={18} aria-hidden />
                  ออกจากระบบ
                </button>
              </>
            ) : (
              <NavLink to="/login" className="nav-link">
                <UserRound size={18} aria-hidden />
                เข้าสู่ระบบ
              </NavLink>
            )}
            <Link to="/sell" className="btn btn-sell">
              <Plus size={18} strokeWidth={2.5} aria-hidden />
              ลงขาย
            </Link>
          </nav>
        </div>
      </header>

      <main id="main" className="container">
        <Routes>
          <Route path="/" element={<Home />} />
          <Route path="/listing/:id" element={<ListingDetail />} />
          <Route path="/login" element={<AuthPage mode="login" />} />
          <Route path="/register" element={<AuthPage mode="register" />} />
          <Route path="/sell" element={<RequireUser><ListingForm /></RequireUser>} />
          <Route path="/listing/:id/edit" element={<RequireUser><ListingForm /></RequireUser>} />
          <Route path="/me/listings" element={<RequireUser><MyListings /></RequireUser>} />
          <Route path="/orders" element={<RequireUser><Orders /></RequireUser>} />
          <Route
            path="*"
            element={
              <div className="empty">
                <h1>ไม่พบหน้านี้</h1>
                <p>ลิงก์อาจผิด หรือหน้านี้ถูกย้ายไปแล้ว</p>
                <Link to="/" className="btn btn-primary">กลับหน้าแรก</Link>
              </div>
            }
          />
        </Routes>
      </main>

      {/* Phones get a thumb-reachable tab bar instead of the header links. */}
      <nav className="tabbar" aria-label="เมนูหลัก (มือถือ)">
        <NavLink to="/" end className="tabbar-item">
          <House size={22} aria-hidden />
          หน้าแรก
        </NavLink>
        <NavLink to="/sell" className="tabbar-item">
          <Plus size={22} aria-hidden />
          ลงขาย
        </NavLink>
        {user ? (
          <>
            <NavLink to="/orders" className="tabbar-item">
              <span className="tabbar-icon">
                <Inbox size={22} aria-hidden />
                {badge}
              </span>
              คำขอซื้อ
            </NavLink>
            <NavLink to="/me/listings" className="tabbar-item">
              <Package size={22} aria-hidden />
              ของฉัน
            </NavLink>
          </>
        ) : (
          <NavLink to="/login" className="tabbar-item">
            <UserRound size={22} aria-hidden />
            เข้าสู่ระบบ
          </NavLink>
        )}
      </nav>
    </>
  )
}
