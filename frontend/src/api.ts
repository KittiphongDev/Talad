// Thin typed client for the Go API. The token lives in localStorage so a refresh keeps you logged in.

export type User = { id: number; email: string; displayName: string; createdAt: string }

export type Listing = {
  id: number
  sellerId: number
  sellerName: string
  title: string
  description: string
  price: number
  category: string
  condition: string
  imageUrl: string
  status: 'available' | 'sold'
  createdAt: string
  updatedAt: string
}

export type ListingInput = Pick<Listing, 'title' | 'description' | 'price' | 'category' | 'condition' | 'imageUrl'>

export type Order = {
  id: number
  listingId: number
  listingTitle: string
  listingPrice: number
  listingImage: string
  buyerId: number
  buyerName: string
  sellerId: number
  sellerName: string
  message: string
  status: 'pending' | 'accepted' | 'rejected' | 'cancelled' | 'expired'
  contact?: string
  createdAt: string
}

export type ListingPage = { items: Listing[]; total: number }

// Fired after a request is accepted, rejected or cancelled so the header badge refreshes.
export const ORDERS_CHANGED = 'talad:orders-changed'

const TOKEN_KEY = 'talad.token'

export function getToken(): string | null {
  try {
    return localStorage.getItem(TOKEN_KEY)
  } catch {
    return null
  }
}

export function setToken(token: string | null) {
  try {
    if (token) localStorage.setItem(TOKEN_KEY, token)
    else localStorage.removeItem(TOKEN_KEY)
  } catch {
    /* storage unavailable: the session just won't survive a refresh */
  }
}

// The API answers in English; show people the Thai version of the messages they can act on.
const thaiErrors: Record<string, string> = {
  'account no longer exists': 'ไม่พบบัญชีนี้แล้ว ลองเข้าสู่ระบบใหม่',
  'description is too long (max 2000 characters)': 'รายละเอียดยาวเกินไป (ไม่เกิน 2,000 ตัวอักษร)',
  'display name must be 1-40 characters': 'ชื่อที่แสดงต้องยาว 1–40 ตัวอักษร',
  'image must be an uploaded file or an https link': 'รูปต้องอัปโหลดจากเครื่อง หรือเป็นลิงก์ https',
  'invalid JSON body': 'ข้อมูลที่ส่งไม่ถูกต้อง ลองรีเฟรชหน้าแล้วทำใหม่',
  'login required': 'เข้าสู่ระบบก่อนนะ',
  'message is empty': 'พิมพ์ข้อความก่อนส่ง',
  'message is too long': 'ข้อความยาวเกิน 1,000 ตัวอักษร',
  'image dimensions are too large': 'รูปใหญ่เกินไป ลองย่อรูปก่อนอัปโหลด',
  'could not read this image': 'เปิดไฟล์รูปนี้ไม่ได้ ลองใช้รูปอื่น',
  'too many requests, try again shortly': 'ทำรายการถี่เกินไป รอสักครู่แล้วลองใหม่',
  'message is too long (max 500 characters)': 'ข้อความยาวเกินไป (ไม่เกิน 500 ตัวอักษร)',
  'not found': 'ไม่พบรายการนี้ อาจถูกลบไปแล้ว',
  'only JPG, PNG, WEBP or GIF images are allowed': 'ใช้ได้เฉพาะรูป JPG, PNG, WEBP หรือ GIF',
  'password must be 8-72 characters': 'รหัสผ่านต้องยาว 8–72 ตัวอักษร',
  'please choose a category': 'เลือกหมวดหมู่ก่อน',
  'please choose an image up to 4 MB': 'รูปต้องไม่เกิน 4 MB',
  'please choose the item condition': 'เลือกสภาพสินค้าก่อน',
  'please enter a valid email': 'อีเมลไม่ถูกต้อง',
  'price must be between 0 and 10,000,000 baht': 'ราคาต้องอยู่ระหว่าง 0–10,000,000 บาท',
  'session expired, please log in again': 'หมดเวลาใช้งาน เข้าสู่ระบบใหม่อีกครั้ง',
  "sold items can't be deleted": 'ลบของที่ขายไปแล้วไม่ได้',
  "sold items can't be edited": 'แก้ไขของที่ขายไปแล้วไม่ได้',
  'this email is already registered': 'อีเมลนี้มีบัญชีอยู่แล้ว ลองเข้าสู่ระบบแทน',
  'this item is already sold': 'ของชิ้นนี้ขายไปแล้ว',
  'this request is no longer pending': 'คำขอนี้ถูกตอบไปแล้ว รีเฟรชเพื่อดูสถานะล่าสุด',
  'title must be 3-80 characters': 'ชื่อสินค้าต้องยาว 3–80 ตัวอักษร',
  'wrong email or password': 'อีเมลหรือรหัสผ่านไม่ถูกต้อง',
  'you already sent a request for this item': 'คุณส่งคำขอซื้อชิ้นนี้ไปแล้ว',
  'you are not allowed to do this': 'คุณไม่มีสิทธิ์ทำรายการนี้',
  "you can't buy your own item": 'ซื้อของตัวเองไม่ได้',
}

export type ChatMessage = {
  id: number
  orderId: number
  senderId: number
  senderName: string
  body: string
  createdAt: string
}

export class ApiError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  let payload: BodyInit | undefined
  if (body instanceof FormData) payload = body
  else if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    payload = JSON.stringify(body)
  }
  const res = await fetch(path, { method, headers, body: payload })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    if (res.status === 401 && token) setToken(null)
    const msg: string | undefined = data.error
    throw new ApiError(res.status, (msg && thaiErrors[msg]) || (res.status >= 500 ? 'ระบบขัดข้อง ลองใหม่อีกครั้ง' : msg ?? `ทำรายการไม่สำเร็จ (${res.status})`))
  }
  return data as T
}

export const api = {
  register: (email: string, password: string, displayName: string) =>
    request<{ token: string; user: User }>('POST', '/api/auth/register', { email, password, displayName }),
  login: (email: string, password: string) =>
    request<{ token: string; user: User }>('POST', '/api/auth/login', { email, password }),
  me: () => request<User>('GET', '/api/me'),

  listings: (params: Record<string, string>) =>
    request<ListingPage>('GET', '/api/listings?' + new URLSearchParams(params)),
  listing: (id: number) => request<Listing>('GET', `/api/listings/${id}`),
  myListings: () => request<ListingPage>('GET', '/api/me/listings'),
  createListing: (input: ListingInput) => request<Listing>('POST', '/api/listings', input),
  updateListing: (id: number, input: ListingInput) => request<Listing>('PUT', `/api/listings/${id}`, input),
  deleteListing: (id: number) => request<void>('DELETE', `/api/listings/${id}`),

  buy: (listingId: number, message: string) => request<Order>('POST', `/api/listings/${listingId}/orders`, { message }),
  incoming: () => request<Order[]>('GET', '/api/orders/incoming'),
  outgoing: () => request<Order[]>('GET', '/api/orders/outgoing'),
  orderAction: (id: number, action: 'accept' | 'reject' | 'cancel') =>
    request<Order>('POST', `/api/orders/${id}/${action}`),

  messages: (orderId: number, after: number) => request<ChatMessage[]>('GET', `/api/orders/${orderId}/messages?after=${after}`),
  sendMessage: (orderId: number, body: string) => request<ChatMessage>('POST', `/api/orders/${orderId}/messages`, { body }),

  upload: (file: File) => {
    const fd = new FormData()
    fd.append('image', file)
    return request<{ url: string }>('POST', '/api/uploads', fd)
  },
}

// ---------- display helpers (Thai UI) ----------

export const categories: Record<string, string> = {
  electronics: 'อิเล็กทรอนิกส์',
  fashion: 'เสื้อผ้าแฟชั่น',
  books: 'หนังสือ',
  home: 'ของใช้ในบ้าน',
  sports: 'กีฬา',
  hobby: 'งานอดิเรก',
  other: 'อื่น ๆ',
}

export const conditions: Record<string, string> = {
  new: 'ใหม่',
  like_new: 'เหมือนใหม่',
  good: 'สภาพดี',
  fair: 'มีตำหนิ',
}

export const orderStatus: Record<Order['status'], string> = {
  pending: 'รอผู้ขายตอบ',
  accepted: 'ตกลงซื้อขายแล้ว',
  rejected: 'ผู้ขายปฏิเสธ',
  cancelled: 'ยกเลิกแล้ว',
  expired: 'หมดอายุ (ผู้ขายไม่ตอบใน 3 วัน)',
}

export const baht = (n: number) => '฿' + n.toLocaleString('th-TH')

export function timeAgo(iso: string): string {
  const s = (Date.now() - new Date(iso).getTime()) / 1000
  if (s < 60) return 'เมื่อสักครู่'
  if (s < 3600) return `${Math.floor(s / 60)} นาทีที่แล้ว`
  if (s < 86400) return `${Math.floor(s / 3600)} ชั่วโมงที่แล้ว`
  return `${Math.floor(s / 86400)} วันที่แล้ว`
}
