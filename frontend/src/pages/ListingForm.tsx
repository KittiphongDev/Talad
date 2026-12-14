import { useEffect, useState, type DragEvent, type FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ImagePlus } from 'lucide-react'
import { api, categories, conditions, type ListingInput } from '../api'
import { useToast } from '../toast'
import { useConfirm } from '../confirm'

const empty: ListingInput = { title: '', description: '', price: 0, category: '', condition: '', imageUrl: '' }

const conditionHelp: Record<string, string> = {
  new: 'ยังไม่แกะ หรือไม่เคยใช้',
  like_new: 'ใช้น้อย ไม่มีรอย',
  good: 'มีรอยใช้งานปกติ ทำงานดี',
  fair: 'มีตำหนิที่เห็นได้ บอกไว้ในรายละเอียด',
}

export default function ListingForm() {
  const { id } = useParams()
  const editId = id ? Number(id) : null
  const navigate = useNavigate()
  const notify = useToast()
  const confirm = useConfirm()
  const [form, setForm] = useState<ListingInput>(empty)
  const [priceText, setPriceText] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [uploading, setUploading] = useState(false)
  const [dragging, setDragging] = useState(false)
  const [dirty, setDirty] = useState(false)

  // Warn before a refresh or tab close throws away a half-written listing.
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => e.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  useEffect(() => {
    if (!editId) return
    api
      .listing(editId)
      .then((l) => {
        setForm({ title: l.title, description: l.description, price: l.price, category: l.category, condition: l.condition, imageUrl: l.imageUrl })
        setPriceText(String(l.price))
      })
      .catch((e) => setError(e.message))
  }, [editId])

  const set = (k: keyof ListingInput, v: string | number) => {
    setDirty(true)
    setForm((f) => ({ ...f, [k]: v }))
  }

  async function onFile(file: File | undefined) {
    if (!file) return
    if (file.size > 5 * 1024 * 1024) {
      setError('รูปต้องไม่เกิน 5 MB')
      return
    }
    setUploading(true)
    setError('')
    try {
      const { url } = await api.upload(file)
      set('imageUrl', url)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setUploading(false)
    }
  }

  function onDrop(e: DragEvent) {
    e.preventDefault()
    setDragging(false)
    onFile(e.dataTransfer.files?.[0])
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    const price = Number(priceText)
    if (priceText === '' || !Number.isInteger(price)) {
      setError('ใส่ราคาเป็นจำนวนเต็มบาท')
      return
    }
    setBusy(true)
    setError('')
    try {
      const input = { ...form, price }
      const saved = editId ? await api.updateListing(editId, input) : await api.createListing(input)
      setDirty(false)
      notify(editId ? 'บันทึกการแก้ไขแล้ว' : 'ลงขายแล้ว ประกาศของคุณขึ้นหน้าแรกแล้ว')
      navigate(`/listing/${saved.id}`)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="form-page" onSubmit={submit}>
      <h1>{editId ? 'แก้ไขประกาศ' : 'ลงขายสินค้า'}</h1>

      <div className="form-grid">
        <div>
          <label
            className={`dropzone ${dragging ? 'dropzone-on' : ''} ${form.imageUrl ? 'dropzone-filled' : ''}`}
            onDragOver={(e) => {
              e.preventDefault()
              setDragging(true)
            }}
            onDragLeave={() => setDragging(false)}
            onDrop={onDrop}
          >
            {form.imageUrl ? (
              <img src={form.imageUrl} alt="รูปสินค้าที่เลือก" />
            ) : (
              <span className="dropzone-empty">
                <ImagePlus size={36} strokeWidth={1.5} aria-hidden />
                <strong>{uploading ? 'กำลังอัปโหลด…' : 'เพิ่มรูปสินค้า'}</strong>
                <span className="small">ลากรูปมาวาง หรือคลิกเพื่อเลือก</span>
              </span>
            )}
            <input
              type="file"
              className="visually-hidden"
              accept="image/png,image/jpeg,image/webp,image/gif"
              onChange={(e) => onFile(e.target.files?.[0])}
              aria-label="เลือกรูปสินค้า"
            />
          </label>
          <p className="muted small dropzone-hint">
            {form.imageUrl ? (uploading ? 'กำลังอัปโหลด…' : 'คลิกที่รูปเพื่อเปลี่ยน') : 'JPG, PNG, WEBP ไม่เกิน 5 MB รูปชัดช่วยให้ขายไวขึ้น'}
          </p>
        </div>

        <div>
          <label className="field">
            <span>ชื่อสินค้า</span>
            <input required minLength={3} maxLength={80} value={form.title} onChange={(e) => set('title', e.target.value)} placeholder="เช่น iPad Air 5 64GB สีฟ้า" />
            <span className="hint">{form.title.length}/80</span>
          </label>

          <label className="field">
            <span>ราคา</span>
            <span className="input-prefix">
              <span aria-hidden>฿</span>
              <input required inputMode="numeric" value={priceText} onChange={(e) => {
                  setDirty(true)
                  setPriceText(e.target.value.replace(/[^\d]/g, ''))
                }} placeholder="0" aria-label="ราคา (บาท)" />
            </span>
            <span className="hint">ใส่ 0 ถ้าจะให้ฟรี</span>
          </label>

          <div className="row">
            <label className="field grow">
              <span>หมวดหมู่</span>
              <select required value={form.category} onChange={(e) => set('category', e.target.value)}>
                <option value="" disabled>เลือกหมวดหมู่</option>
                {Object.entries(categories).map(([k, v]) => (
                  <option key={k} value={k}>{v}</option>
                ))}
              </select>
            </label>
            <label className="field grow">
              <span>สภาพ</span>
              <select required value={form.condition} onChange={(e) => set('condition', e.target.value)}>
                <option value="" disabled>เลือกสภาพ</option>
                {Object.entries(conditions).map(([k, v]) => (
                  <option key={k} value={k}>{v}</option>
                ))}
              </select>
              {form.condition && <span className="hint">{conditionHelp[form.condition]}</span>}
            </label>
          </div>

          <label className="field">
            <span>รายละเอียด <span className="muted">(ไม่บังคับ)</span></span>
            <textarea rows={5} maxLength={2000} value={form.description} onChange={(e) => set('description', e.target.value)} placeholder="ตำหนิ อายุการใช้งาน ของที่ให้ไปด้วย จุดนัดรับ" />
            <span className="hint">{form.description.length}/2000</span>
          </label>

          {error && <p className="error" role="alert">{error}</p>}
          <div className="form-actions">
            <button
              type="button"
              className="btn btn-secondary"
              onClick={async () => {
                if (dirty && !(await confirm({ title: 'ทิ้งข้อมูลที่กรอกไว้?', message: 'สิ่งที่พิมพ์และรูปที่เลือกในหน้านี้จะหายไป', confirmLabel: 'ทิ้งข้อมูล', cancelLabel: 'กรอกต่อ', danger: true }))) return
                navigate(-1)
              }}
            >
              ยกเลิก
            </button>
            <button className="btn btn-primary btn-lg" disabled={busy || uploading}>
              {busy ? 'กำลังบันทึก…' : editId ? 'บันทึกการแก้ไข' : 'ลงขาย'}
            </button>
          </div>
        </div>
      </div>
    </form>
  )
}
