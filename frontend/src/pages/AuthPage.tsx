import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { Eye, EyeOff } from 'lucide-react'
import { api } from '../api'
import { useAuth } from '../auth'
import { useToast } from '../toast'

export default function AuthPage({ mode }: { mode: 'login' | 'register' }) {
  const { signIn } = useAuth()
  const navigate = useNavigate()
  const notify = useToast()
  const [params] = useSearchParams()
  // Only allow in-app paths so a crafted link can't bounce people to another site.
  const rawNext = params.get('next') ?? '/'
  const next = rawNext.startsWith('/') && !rawNext.startsWith('//') ? rawNext : '/'
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [name, setName] = useState('')
  const [show, setShow] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const isRegister = mode === 'register'
  const carry = next !== '/' ? `?next=${encodeURIComponent(next)}` : ''

  async function submit(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      const res = isRegister ? await api.register(email, password, name) : await api.login(email, password)
      signIn(res.token, res.user)
      notify(isRegister ? `ยินดีต้อนรับ ${res.user.displayName}` : `เข้าสู่ระบบแล้ว`)
      navigate(next, { replace: true })
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="auth" onSubmit={submit}>
      <h1>{isRegister ? 'สมัครสมาชิก' : 'เข้าสู่ระบบ'}</h1>
      <p className="muted">{isRegister ? 'สมัครฟรี ใช้อีเมลเดียวทั้งซื้อและขาย' : 'เข้าสู่ระบบเพื่อขอซื้อหรือลงขายของ'}</p>
      {isRegister && (
        <label className="field">
          <span>ชื่อที่แสดง</span>
          <input required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} autoComplete="nickname" />
          <span className="hint">ผู้ซื้อและผู้ขายจะเห็นชื่อนี้</span>
        </label>
      )}
      <label className="field">
        <span>อีเมล</span>
        <input required type="email" value={email} onChange={(e) => setEmail(e.target.value)} autoComplete="email" />
      </label>
      <label className="field">
        <span>รหัสผ่าน</span>
        <span className="input-suffix">
          <input
            required
            type={show ? 'text' : 'password'}
            minLength={isRegister ? 8 : undefined}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            autoComplete={isRegister ? 'new-password' : 'current-password'}
          />
          <button type="button" onClick={() => setShow((s) => !s)} aria-label={show ? 'ซ่อนรหัสผ่าน' : 'แสดงรหัสผ่าน'}>
            {show ? <EyeOff size={18} aria-hidden /> : <Eye size={18} aria-hidden />}
          </button>
        </span>
        {isRegister && <span className="hint">อย่างน้อย 8 ตัวอักษร</span>}
      </label>
      {error && <p className="error" role="alert">{error}</p>}
      <button className="btn btn-primary btn-block btn-lg" disabled={busy}>
        {busy ? 'กำลังดำเนินการ…' : isRegister ? 'สมัครสมาชิก' : 'เข้าสู่ระบบ'}
      </button>
      <p className="muted center">
        {isRegister ? (
          <>มีบัญชีแล้ว? <Link to={`/login${carry}`}>เข้าสู่ระบบ</Link></>
        ) : (
          <>ยังไม่มีบัญชี? <Link to={`/register${carry}`}>สมัครสมาชิก</Link></>
        )}
      </p>
    </form>
  )
}
