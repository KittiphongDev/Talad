import { Link } from 'react-router-dom'
import { ImageOff } from 'lucide-react'
import { categoryIcons } from './categoryIcons'
import { baht, conditions, timeAgo, type Listing } from '../api'

// Listings without a photo show their category's icon so the grid still scans by kind of item.
// Uploaded photos have a small JPEG preview; grids use it instead of the full photo.
const thumbOf = (src: string) => (src.startsWith('/uploads/') ? `${src}?size=thumb` : src)

export function ItemImage({ src, alt, category, className, thumb }: { src: string; alt: string; category?: string; className?: string; thumb?: boolean }) {
  if (src) return <img src={thumb ? thumbOf(src) : src} alt={alt} className={className} loading="lazy" decoding="async" />
  const Icon = (category && categoryIcons[category]) || ImageOff
  return (
    <div className={`img-placeholder ${className ?? ''}`} role="img" aria-label={`${alt} (ไม่มีรูป)`}>
      <Icon size={44} strokeWidth={1.25} aria-hidden />
      <span>ไม่มีรูป</span>
    </div>
  )
}

export function ConditionTag({ value }: { value: string }) {
  return <span className={`cond cond-${value}`}>{conditions[value]}</span>
}

export default function ListingCard({ item }: { item: Listing }) {
  const sold = item.status === 'sold'
  return (
    <Link to={`/listing/${item.id}`} className={`card ${sold ? 'card-sold' : ''}`}>
      <div className="card-photo">
        <ItemImage src={item.imageUrl} alt={item.title} category={item.category} thumb />
        {sold && <span className="sold-badge">ขายแล้ว</span>}
      </div>
      <div className="card-body">
        <h3 className="card-title">{item.title}</h3>
        <p className="price">{baht(item.price)}</p>
        <p className="card-meta">
          <ConditionTag value={item.condition} />
          <span>{timeAgo(item.createdAt)}</span>
        </p>
        <p className="card-seller">{item.sellerName}</p>
      </div>
    </Link>
  )
}

export function CardSkeleton() {
  return (
    <div className="card card-skeleton" aria-hidden>
      <div className="card-photo shimmer" />
      <div className="card-body">
        <div className="line shimmer" style={{ width: '90%' }} />
        <div className="line shimmer" style={{ width: '40%', height: 18 }} />
        <div className="line shimmer" style={{ width: '60%' }} />
      </div>
    </div>
  )
}

export function Grid({ items, loading }: { items: Listing[] | undefined; loading: boolean }) {
  return (
    <div className="grid" aria-busy={loading}>
      {loading ? Array.from({ length: 10 }, (_, i) => <CardSkeleton key={i} />) : items?.map((item) => <ListingCard key={item.id} item={item} />)}
    </div>
  )
}
