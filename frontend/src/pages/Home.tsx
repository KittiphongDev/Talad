import { useEffect, useState, type FormEvent } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { LayoutGrid, SlidersHorizontal, X } from 'lucide-react'
import { api, categories, type ListingPage } from '../api'
import { Grid } from '../components/ListingCard'
import { categoryIcons } from '../components/categoryIcons'

const PAGE_SIZE = 24

export default function Home() {
  const [params, setParams] = useSearchParams()
  const [page, setPage] = useState<ListingPage | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const q = params.get('q') ?? ''
  const category = params.get('category') ?? ''
  const sort = params.get('sort') ?? (q ? 'relevance' : 'new')
  const minPrice = params.get('minPrice') ?? ''
  const maxPrice = params.get('maxPrice') ?? ''
  const offset = Number(params.get('offset') ?? 0)
  const [showPrice, setShowPrice] = useState(false)
  const [min, setMin] = useState(minPrice)
  const [max, setMax] = useState(maxPrice)
  useEffect(() => {
    setMin(minPrice)
    setMax(maxPrice)
  }, [minPrice, maxPrice])

  useEffect(() => {
    const query: Record<string, string> = { limit: String(PAGE_SIZE), offset: String(offset), sort }
    for (const [k, v] of Object.entries({ q, category, minPrice, maxPrice })) if (v) query[k] = v
    setError('')
    setLoading(true)
    api
      .listings(query)
      .then(setPage)
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false))
  }, [params]) // eslint-disable-line react-hooks/exhaustive-deps

  const update = (changes: Record<string, string>) => {
    const next = new URLSearchParams(params)
    for (const [k, v] of Object.entries(changes)) {
      if (v) next.set(k, v)
      else next.delete(k)
    }
    if (!('offset' in changes)) next.delete('offset')
    setParams(next)
  }

  function applyPrice(e: FormEvent) {
    e.preventDefault()
    let lo = min, hi = max
    if (lo && hi && Number(lo) > Number(hi)) [lo, hi] = [hi, lo] // forgive a swapped range instead of showing nothing
    update({ minPrice: lo, maxPrice: hi })
  }

  const filtered = Boolean(q || category || minPrice || maxPrice)
  const heading = q ? `ผลการค้นหา “${q}”` : category ? categories[category] : 'ของมือสองล่าสุด'

  return (
    <>
      <nav className="cats" aria-label="หมวดหมู่">
        <button className={`cat ${!category ? 'cat-on' : ''}`} aria-pressed={!category} onClick={() => update({ category: '' })}>
          <LayoutGrid size={20} aria-hidden />
          ทั้งหมด
        </button>
        {Object.entries(categories).map(([key, label]) => {
          const Icon = categoryIcons[key]
          return (
            <button key={key} className={`cat ${category === key ? 'cat-on' : ''}`} aria-pressed={category === key} onClick={() => update({ category: key })}>
              <Icon size={20} aria-hidden />
              {label}
            </button>
          )
        })}
      </nav>

      <div className="results-head">
        <div>
          <h1>{heading}</h1>
          <p className="muted" aria-live="polite">
            {loading ? 'กำลังโหลด…' : page ? `${page.total.toLocaleString('th-TH')} รายการ` : ''}
          </p>
        </div>
        <div className="filters">
          <button
            type="button"
            className={`btn btn-secondary price-toggle ${minPrice || maxPrice ? 'price-toggle-on' : ''}`}
            aria-expanded={showPrice}
            aria-controls="price-filter"
            onClick={() => setShowPrice((v) => !v)}
          >
            <SlidersHorizontal size={16} aria-hidden /> ช่วงราคา
          </button>
          <form id="price-filter" className={`price-filter ${showPrice ? 'price-filter-open' : ''}`} onSubmit={applyPrice} aria-label="กรองตามราคา">
            <input type="number" min={0} inputMode="numeric" aria-label="ราคาต่ำสุด" placeholder="฿ ต่ำสุด" value={min} onChange={(e) => setMin(e.target.value)} />
            <span aria-hidden>ถึง</span>
            <input type="number" min={0} inputMode="numeric" aria-label="ราคาสูงสุด" placeholder="฿ สูงสุด" value={max} onChange={(e) => setMax(e.target.value)} />
            <button className="btn btn-secondary">กรอง</button>
          </form>
          <label className="sort">
            <span className="visually-hidden">เรียงตาม</span>
            <select value={sort} onChange={(e) => update({ sort: e.target.value })}>
              {q && <option value="relevance">ตรงที่สุด</option>}
              <option value="new">ลงล่าสุด</option>
              <option value="price_asc">ราคาถูกก่อน</option>
              <option value="price_desc">ราคาแพงก่อน</option>
            </select>
          </label>
        </div>
      </div>

      {filtered && (
        <div className="active-filters">
          {q && <FilterChip label={`คำค้น: ${q}`} onClear={() => update({ q: '' })} />}
          {category && <FilterChip label={categories[category]} onClear={() => update({ category: '' })} />}
          {(minPrice || maxPrice) && (
            <FilterChip label={`ราคา ${minPrice || '0'} ถึง ${maxPrice || 'ไม่จำกัด'} บาท`} onClear={() => update({ minPrice: '', maxPrice: '' })} />
          )}
          <button className="link" onClick={() => setParams(new URLSearchParams(sort !== 'new' && sort !== 'relevance' ? { sort } : {}))}>
            ล้างทั้งหมด
          </button>
        </div>
      )}

      {error ? (
        <div className="empty">
          <p>โหลดรายการไม่สำเร็จ: {error}</p>
          <button className="btn btn-primary" onClick={() => setParams(new URLSearchParams(params))}>
            ลองใหม่
          </button>
        </div>
      ) : !loading && page?.items.length === 0 ? (
        <div className="empty">
          <h2>ไม่เจอของที่ตรงกับตัวกรองนี้</h2>
          <p>ลองคำค้นที่สั้นลง หรือล้างตัวกรองแล้วดูทั้งหมด</p>
          <div className="row center">
            <button className="btn btn-primary" onClick={() => setParams(new URLSearchParams())}>
              ดูของทั้งหมด
            </button>
            <Link to="/sell" className="btn btn-secondary">
              มีของแบบนี้? ลงขายเลย
            </Link>
          </div>
        </div>
      ) : (
        <Grid items={page?.items} loading={loading} />
      )}

      {page && page.total > PAGE_SIZE && (
        <nav className="pager" aria-label="เลือกหน้า">
          <button className="btn btn-secondary" disabled={offset === 0} onClick={() => update({ offset: String(Math.max(0, offset - PAGE_SIZE)) })}>
            ก่อนหน้า
          </button>
          <span className="muted">
            หน้า {offset / PAGE_SIZE + 1} จาก {Math.ceil(page.total / PAGE_SIZE)}
          </span>
          <button className="btn btn-secondary" disabled={offset + PAGE_SIZE >= page.total} onClick={() => update({ offset: String(offset + PAGE_SIZE) })}>
            ถัดไป
          </button>
        </nav>
      )}
    </>
  )
}

function FilterChip({ label, onClear }: { label: string; onClear: () => void }) {
  return (
    <span className="filter-chip">
      {label}
      <button onClick={onClear} aria-label={`ลบตัวกรอง ${label}`}>
        <X size={14} aria-hidden />
      </button>
    </span>
  )
}
