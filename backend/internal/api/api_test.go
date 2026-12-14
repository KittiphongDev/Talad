package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/KittiphongDev/talad/backend/internal/api"
	"github.com/KittiphongDev/talad/backend/internal/auth"
	"github.com/KittiphongDev/talad/backend/internal/chat"
	"github.com/KittiphongDev/talad/backend/internal/db"
	"github.com/KittiphongDev/talad/backend/internal/ratelimit"
	"github.com/KittiphongDev/talad/backend/internal/store"
)

// These are integration tests: they need a real PostgreSQL database in TEST_DATABASE_URL.
// Every test starts from empty tables.

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newServerWith(t, func(*api.Server) {})
}

// newServerWith lets a test adjust the server (limits, logger) before it starts.
func newServerWith(t *testing.T, configure func(*api.Server)) *httptest.Server {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `DROP TABLE IF EXISTS messages, images, orders, listings, users CASCADE`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	srv := &api.Server{
		Store:  store.New(pool),
		Tokens: auth.Tokens{Secret: []byte("test-secret"), TTL: time.Hour},
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	srv.Chat = chat.NewHub(pool, srv.Log)
	configure(srv)
	ts := httptest.NewServer(srv.Routes())
	t.Cleanup(ts.Close)
	return ts
}

type client struct {
	t     *testing.T
	base  string
	token string
}

// do sends a JSON request, checks the status code and decodes the response into out (if not nil).
func (c *client) do(method, path string, body any, wantStatus int, out any) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		c.t.Fatalf("%s %s: status %d, want %d; body: %s", method, path, resp.StatusCode, wantStatus, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("decode %s: %v (%s)", path, err, raw)
		}
	}
}

func register(t *testing.T, base, email, name string) *client {
	t.Helper()
	c := &client{t: t, base: base}
	var resp struct {
		Token string     `json:"token"`
		User  store.User `json:"user"`
	}
	c.do("POST", "/api/auth/register", map[string]string{"email": email, "password": "password123", "displayName": name}, 201, &resp)
	c.token = resp.Token
	return c
}

func sampleListing(title string, price int) store.ListingInput {
	return store.ListingInput{Title: title, Description: "used for one semester", Price: price, Category: "books", Condition: "good"}
}

func TestAuth(t *testing.T) {
	ts := newServer(t)
	anon := &client{t: t, base: ts.URL}

	register(t, ts.URL, "Alice@Example.com", "Alice")

	// The same email (any case) can't register twice.
	anon.do("POST", "/api/auth/register", map[string]string{"email": "alice@example.com", "password": "password123", "displayName": "A2"}, 409, nil)
	// Input validation.
	anon.do("POST", "/api/auth/register", map[string]string{"email": "not-an-email", "password": "password123", "displayName": "X"}, 400, nil)
	anon.do("POST", "/api/auth/register", map[string]string{"email": "bob@example.com", "password": "short", "displayName": "Bob"}, 400, nil)

	// Login works with the right password only.
	anon.do("POST", "/api/auth/login", map[string]string{"email": "alice@example.com", "password": "wrong-password"}, 401, nil)
	var login struct {
		Token string `json:"token"`
	}
	anon.do("POST", "/api/auth/login", map[string]string{"email": "alice@example.com", "password": "password123"}, 200, &login)

	me := &client{t: t, base: ts.URL, token: login.Token}
	var u store.User
	me.do("GET", "/api/me", nil, 200, &u)
	if u.Email != "alice@example.com" || u.DisplayName != "Alice" {
		t.Fatalf("unexpected user %+v", u)
	}

	// Protected routes reject missing or forged tokens.
	anon.do("GET", "/api/me", nil, 401, nil)
	(&client{t: t, base: ts.URL, token: "forged.token.value"}).do("GET", "/api/me", nil, 401, nil)
}

func TestListingCRUDAndPermissions(t *testing.T) {
	ts := newServer(t)
	alice := register(t, ts.URL, "alice@example.com", "Alice")
	bob := register(t, ts.URL, "bob@example.com", "Bob")
	anon := &client{t: t, base: ts.URL}

	// Validation.
	bad := sampleListing("ab", 100)
	alice.do("POST", "/api/listings", bad, 400, nil)
	bad = sampleListing("Calculus textbook", 100)
	bad.Category = "weapons"
	alice.do("POST", "/api/listings", bad, 400, nil)
	anon.do("POST", "/api/listings", sampleListing("Calculus textbook", 100), 401, nil)

	var l store.Listing
	alice.do("POST", "/api/listings", sampleListing("Calculus textbook", 350), 201, &l)
	if l.SellerName != "Alice" || l.Status != "available" || l.Price != 350 {
		t.Fatalf("unexpected listing %+v", l)
	}

	// Anyone can read it.
	var got store.Listing
	anon.do("GET", fmt.Sprintf("/api/listings/%d", l.ID), nil, 200, &got)
	anon.do("GET", "/api/listings/999999", nil, 404, nil)

	// Only the owner can edit or delete.
	upd := sampleListing("Calculus textbook (2nd ed.)", 300)
	bob.do("PUT", fmt.Sprintf("/api/listings/%d", l.ID), upd, 403, nil)
	alice.do("PUT", fmt.Sprintf("/api/listings/%d", l.ID), upd, 200, &got)
	if got.Title != "Calculus textbook (2nd ed.)" || got.Price != 300 {
		t.Fatalf("update not applied: %+v", got)
	}
	bob.do("DELETE", fmt.Sprintf("/api/listings/%d", l.ID), nil, 403, nil)
	alice.do("DELETE", fmt.Sprintf("/api/listings/%d", l.ID), nil, 204, nil)
	anon.do("GET", fmt.Sprintf("/api/listings/%d", l.ID), nil, 404, nil)
}

func TestSearchFilterSort(t *testing.T) {
	ts := newServer(t)
	alice := register(t, ts.URL, "alice@example.com", "Alice")
	anon := &client{t: t, base: ts.URL}

	items := []store.ListingInput{
		{Title: "iPad Air 5", Price: 12000, Category: "electronics", Condition: "like_new"},
		{Title: "Desk lamp", Price: 250, Category: "home", Condition: "good"},
		{Title: "Physics book", Description: "covers mechanics", Price: 180, Category: "books", Condition: "fair"},
		{Title: "Mechanical keyboard", Price: 1500, Category: "electronics", Condition: "good"},
	}
	for _, in := range items {
		alice.do("POST", "/api/listings", in, 201, nil)
	}

	var page store.ListingPage
	anon.do("GET", "/api/listings?category=electronics&sort=price_asc", nil, 200, &page)
	if page.Total != 2 || page.Items[0].Title != "Mechanical keyboard" {
		t.Fatalf("category filter/sort wrong: %+v", page)
	}
	// Text search covers title and description, case-insensitive.
	anon.do("GET", "/api/listings?q=MECHANIC", nil, 200, &page)
	if page.Total != 2 {
		t.Fatalf("search should match title and description, got %d", page.Total)
	}
	anon.do("GET", "/api/listings?minPrice=200&maxPrice=2000&sort=price_desc", nil, 200, &page)
	if page.Total != 2 || page.Items[0].Price != 1500 || page.Items[1].Price != 250 {
		t.Fatalf("price range wrong: %+v", page)
	}
	anon.do("GET", "/api/listings?limit=1&offset=1", nil, 200, &page)
	if page.Total != 4 || len(page.Items) != 1 {
		t.Fatalf("pagination wrong: total=%d items=%d", page.Total, len(page.Items))
	}
	anon.do("GET", "/api/listings?minPrice=abc", nil, 400, nil)
}

func TestBuyFlow(t *testing.T) {
	ts := newServer(t)
	seller := register(t, ts.URL, "seller@example.com", "Seller")
	buyer1 := register(t, ts.URL, "buyer1@example.com", "Buyer One")
	buyer2 := register(t, ts.URL, "buyer2@example.com", "Buyer Two")

	var l store.Listing
	seller.do("POST", "/api/listings", sampleListing("Rice cooker", 400), 201, &l)
	buy := fmt.Sprintf("/api/listings/%d/orders", l.ID)

	// Sellers can't buy their own item; buyers can't send two open requests.
	seller.do("POST", buy, map[string]string{"message": "me"}, 400, nil)
	var o1, o2 store.Order
	buyer1.do("POST", buy, map[string]string{"message": "Can pick up at Siam"}, 201, &o1)
	buyer1.do("POST", buy, map[string]string{"message": "again"}, 409, nil)
	buyer2.do("POST", buy, map[string]string{"message": ""}, 201, &o2)

	// Contact details stay hidden while pending.
	if o1.Contact != "" {
		t.Fatalf("contact leaked before acceptance: %q", o1.Contact)
	}

	var incoming []store.Order
	seller.do("GET", "/api/orders/incoming", nil, 200, &incoming)
	if len(incoming) != 2 {
		t.Fatalf("seller should see 2 requests, got %d", len(incoming))
	}

	// Buyers can't accept; the seller accepts buyer1.
	buyer1.do("POST", fmt.Sprintf("/api/orders/%d/accept", o1.ID), nil, 404, nil)
	var accepted store.Order
	seller.do("POST", fmt.Sprintf("/api/orders/%d/accept", o1.ID), nil, 200, &accepted)
	if accepted.Status != "accepted" || accepted.Contact != "buyer1@example.com" {
		t.Fatalf("seller should now see buyer contact: %+v", accepted)
	}

	// The listing is sold, the other request was rejected, and buyer1 sees the seller's email.
	var got store.Listing
	seller.do("GET", fmt.Sprintf("/api/listings/%d", l.ID), nil, 200, &got)
	if got.Status != "sold" {
		t.Fatalf("listing should be sold, got %s", got.Status)
	}
	var out2 []store.Order
	buyer2.do("GET", "/api/orders/outgoing", nil, 200, &out2)
	if len(out2) != 1 || out2[0].Status != "rejected" {
		t.Fatalf("other buyer should be rejected: %+v", out2)
	}
	var out1 []store.Order
	buyer1.do("GET", "/api/orders/outgoing", nil, 200, &out1)
	if out1[0].Contact != "seller@example.com" {
		t.Fatalf("buyer should see seller contact after acceptance: %+v", out1[0])
	}

	// Sold items: no new requests, no edits, no deletes, and they leave the public feed.
	buyer2.do("POST", buy, map[string]string{"message": "still there?"}, 409, nil)
	seller.do("PUT", fmt.Sprintf("/api/listings/%d", l.ID), sampleListing("Rice cooker", 1), 409, nil)
	seller.do("DELETE", fmt.Sprintf("/api/listings/%d", l.ID), nil, 409, nil)
	var page store.ListingPage
	buyer2.do("GET", "/api/listings", nil, 200, &page)
	if page.Total != 0 {
		t.Fatalf("sold listing should not be in the public feed")
	}
	// A closed request can't be accepted again.
	seller.do("POST", fmt.Sprintf("/api/orders/%d/accept", o2.ID), nil, 409, nil)
}

func TestRejectAndCancel(t *testing.T) {
	ts := newServer(t)
	seller := register(t, ts.URL, "seller@example.com", "Seller")
	buyer := register(t, ts.URL, "buyer@example.com", "Buyer")
	stranger := register(t, ts.URL, "x@example.com", "Stranger")

	var l store.Listing
	seller.do("POST", "/api/listings", sampleListing("Bike helmet", 500), 201, &l)
	var o store.Order
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", l.ID), map[string]string{}, 201, &o)

	// Strangers can't see or touch it; a buyer can't reject; a seller can't cancel.
	stranger.do("POST", fmt.Sprintf("/api/orders/%d/reject", o.ID), nil, 404, nil)
	buyer.do("POST", fmt.Sprintf("/api/orders/%d/reject", o.ID), nil, 403, nil)
	seller.do("POST", fmt.Sprintf("/api/orders/%d/cancel", o.ID), nil, 403, nil)

	var cancelled store.Order
	buyer.do("POST", fmt.Sprintf("/api/orders/%d/cancel", o.ID), nil, 200, &cancelled)
	if cancelled.Status != "cancelled" {
		t.Fatalf("want cancelled, got %s", cancelled.Status)
	}
	seller.do("POST", fmt.Sprintf("/api/orders/%d/reject", o.ID), nil, 409, nil)

	// After cancelling, the buyer may ask again, and the seller can reject it.
	var again store.Order
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", l.ID), map[string]string{}, 201, &again)
	seller.do("POST", fmt.Sprintf("/api/orders/%d/reject", again.ID), nil, 200, nil)

	var got store.Listing
	seller.do("GET", fmt.Sprintf("/api/listings/%d", l.ID), nil, 200, &got)
	if got.Status != "available" {
		t.Fatalf("rejecting must not change the listing, got %s", got.Status)
	}
}

// Two sellers' accept clicks race for the same item: exactly one request may win.
func TestConcurrentAcceptSellsOnce(t *testing.T) {
	ts := newServer(t)
	seller := register(t, ts.URL, "seller@example.com", "Seller")
	var l store.Listing
	seller.do("POST", "/api/listings", sampleListing("Monitor 27 inch", 3000), 201, &l)

	var ids []int64
	for i := range 5 {
		b := register(t, ts.URL, fmt.Sprintf("b%d@example.com", i), fmt.Sprintf("B%d", i))
		var o store.Order
		b.do("POST", fmt.Sprintf("/api/listings/%d/orders", l.ID), map[string]string{}, 201, &o)
		ids = append(ids, o.ID)
	}

	var wg sync.WaitGroup
	codes := make(chan int, len(ids))
	for _, id := range ids {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			req, _ := http.NewRequest("POST", fmt.Sprintf("%s/api/orders/%d/accept", ts.URL, id), nil)
			req.Header.Set("Authorization", "Bearer "+seller.token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			resp.Body.Close()
			codes <- resp.StatusCode
		}(id)
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == 200 {
			ok++
		} else if c != 409 {
			t.Fatalf("unexpected status %d", c)
		}
	}
	if ok != 1 {
		t.Fatalf("exactly one accept should succeed, got %d", ok)
	}
}

func TestUpload(t *testing.T) {
	ts := newServer(t)
	alice := register(t, ts.URL, "alice@example.com", "Alice")

	send := func(name string, data []byte) (*http.Response, map[string]string) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("image", name)
		fw.Write(data)
		mw.Close()
		req, _ := http.NewRequest("POST", ts.URL+"/api/uploads", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+alice.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]string
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp, out
	}

	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, img)

	resp, out := send("photo.png", pngBuf.Bytes())
	if resp.StatusCode != 201 || out["url"] == "" {
		t.Fatalf("upload failed: %d %v", resp.StatusCode, out)
	}
	get, err := http.Get(ts.URL + out["url"])
	if err != nil || get.StatusCode != 200 {
		t.Fatalf("uploaded file not served: %v %v", err, get.StatusCode)
	}
	get.Body.Close()

	// Non-images are refused even with an image file name.
	resp, _ = send("evil.png", []byte("<script>alert(1)</script>"))
	if resp.StatusCode != 400 {
		t.Fatalf("non-image should be rejected, got %d", resp.StatusCode)
	}
	// Served with the detected type and long-lived caching; unknown names are 404.
	again, _ := http.Get(ts.URL + out["url"])
	if ct := again.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type = %q, want image/png", ct)
	}
	again.Body.Close()
	// The thumbnail is a JPEG made at upload time.
	thumb, _ := http.Get(ts.URL + out["url"] + "?size=thumb")
	thumbBody, _ := io.ReadAll(thumb.Body)
	thumb.Body.Close()
	if thumb.StatusCode != 200 || thumb.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbnail: %d %q", thumb.StatusCode, thumb.Header.Get("Content-Type"))
	}
	if _, format, err := image.DecodeConfig(bytes.NewReader(thumbBody)); err != nil || format != "jpeg" {
		t.Fatalf("thumbnail is not a JPEG: %v %s", err, format)
	}
	// A file that claims to be a PNG but has broken pixel data is refused.
	broken := append([]byte{}, pngBuf.Bytes()[:40]...)
	resp, _ = send("broken.png", broken)
	if resp.StatusCode != 400 {
		t.Fatalf("broken image should be rejected, got %d", resp.StatusCode)
	}
	missing, _ := http.Get(ts.URL + "/uploads/doesnotexist.png")
	if missing.StatusCode != 404 {
		t.Fatalf("missing image should be 404, got %d", missing.StatusCode)
	}
	missing.Body.Close()
	// There is no listing of uploads.
	list, _ := http.Get(ts.URL + "/uploads/")
	if list.StatusCode == 200 {
		t.Fatal("uploads should not be listable")
	}
	list.Body.Close()
}

func TestLoginIsRateLimited(t *testing.T) {
	ts := newServerWith(t, func(s *api.Server) {
		s.Limits = &api.Limits{Auth: ratelimit.New(1, 3)}
	})
	register(t, ts.URL, "mint@example.com", "Mint") // uses one of the three

	c := &client{t: t, base: ts.URL}
	wrong := map[string]string{"email": "mint@example.com", "password": "guess-1234"}
	c.do("POST", "/api/auth/login", wrong, 401, nil)
	c.do("POST", "/api/auth/login", wrong, 401, nil)

	body, _ := json.Marshal(wrong)
	resp, err := http.Post(ts.URL+"/api/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatal("429 should say when to retry")
	}

	// Other endpoints are not affected.
	c.do("GET", "/api/listings", nil, 200, nil)
}

func TestAccessLog(t *testing.T) {
	var buf safeBuffer
	ts := newServerWith(t, func(s *api.Server) {
		s.Log = slog.New(slog.NewJSONHandler(&buf, nil))
	})
	seller := register(t, ts.URL, "beam@example.com", "Beam")
	seller.do("GET", "/api/me", nil, 200, nil)

	var last map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var entry map[string]any
		if err := json.Unmarshal(line, &entry); err != nil {
			t.Fatalf("log line is not JSON: %s", line)
		}
		if entry["path"] == "/api/me" {
			last = entry
		}
	}
	if last == nil {
		t.Fatal("no log line for /api/me")
	}
	if last["status"] != float64(200) || last["method"] != "GET" || last["request_id"] == "" {
		t.Fatalf("unexpected log line: %v", last)
	}
	if _, ok := last["user_id"]; !ok {
		t.Fatalf("log line should name the user: %v", last)
	}
}

// safeBuffer is a bytes.Buffer the server goroutines can write to while the test reads it.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

func TestOldPhotoGetsThumbnailOnFirstRequest(t *testing.T) {
	ts := newServer(t)
	pool, err := db.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	// A photo saved the old way, without a thumbnail.
	img := image.NewRGBA(image.Rect(0, 0, 900, 600))
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO images (name, content_type, data) VALUES ('old.png', 'image/png', $1)`, buf.Bytes()); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Get(ts.URL + "/uploads/old.png?size=thumb")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if resp.StatusCode != 200 || err != nil || cfg.Width != 400 || cfg.Height != 266 {
		t.Fatalf("thumbnail: status %d, %v, %dx%d", resp.StatusCode, err, cfg.Width, cfg.Height)
	}
	var stored bool
	_ = pool.QueryRow(context.Background(), `SELECT thumb IS NOT NULL FROM images WHERE name = 'old.png'`).Scan(&stored)
	if !stored {
		t.Fatal("thumbnail should be saved for next time")
	}
}

func TestSearch(t *testing.T) {
	ts := newServer(t)
	seller := register(t, ts.URL, "mint@example.com", "Mint")
	post := func(title, desc string) {
		in := sampleListing(title, 500)
		in.Description = desc
		seller.do("POST", "/api/listings", in, 201, nil)
	}
	post("คีย์บอร์ด Mechanical Keychron K2", "สวิตช์ Brown ไฟ RGB")
	post("ขาตั้งจอ", "วางคู่กับคีย์บอร์ดได้พอดี")
	post("หนังสือ Calculus Stewart", "มีไฮไลต์บางหน้า")
	post("ส่วนลด 50% ร้านกาแฟ", "")

	titles := func(query string) []string {
		var page struct {
			Items []store.Listing `json:"items"`
		}
		seller.do("GET", "/api/listings?sort=relevance&q="+url.QueryEscape(query), nil, 200, &page)
		var out []string
		for _, l := range page.Items {
			out = append(out, l.Title)
		}
		return out
	}

	// Thai substring with no spaces around it, title match ranked above a description match.
	if got := titles("คีย์บอร์ด"); len(got) != 2 || got[0] != "คีย์บอร์ด Mechanical Keychron K2" {
		t.Fatalf("คีย์บอร์ด → %v", got)
	}
	// Typos still find it.
	for _, typo := range []string{"keychorn", "คียบอด"} {
		if got := titles(typo); len(got) == 0 || got[0] != "คีย์บอร์ด Mechanical Keychron K2" {
			t.Fatalf("%s → %v", typo, got)
		}
	}
	// % is matched literally, not as "anything".
	if got := titles("%"); len(got) != 1 || got[0] != "ส่วนลด 50% ร้านกาแฟ" {
		t.Fatalf("%% → %v", got)
	}
	// Unrelated words find nothing.
	if got := titles("ตู้เย็น"); len(got) != 0 {
		t.Fatalf("ตู้เย็น → %v", got)
	}
}

func TestExpireStaleOrders(t *testing.T) {
	ts := newServerWith(t, func(s *api.Server) { s.CronSecret = "cron-test-secret" })
	seller := register(t, ts.URL, "mint@example.com", "Mint")
	buyer := register(t, ts.URL, "beam@example.com", "Beam")
	var listing store.Listing
	seller.do("POST", "/api/listings", sampleListing("พัดลม", 300), 201, &listing)
	var old, fresh store.Order
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", listing.ID), map[string]string{"message": "สนใจครับ"}, 201, &old)

	pool, err := db.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Make the request four days old.
	if _, err := pool.Exec(context.Background(),
		`UPDATE orders SET created_at = now() - interval '4 days' WHERE id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	var other store.Listing
	seller.do("POST", "/api/listings", sampleListing("โต๊ะ", 500), 201, &other)
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", other.ID), map[string]string{}, 201, &fresh)

	cron := func(secret string) int {
		req, _ := http.NewRequest("GET", ts.URL+"/api/cron/expire-orders", nil)
		if secret != "" {
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := cron(""); code != 401 {
		t.Fatalf("no secret: %d, want 401", code)
	}
	if code := cron("wrong"); code != 401 {
		t.Fatalf("wrong secret: %d, want 401", code)
	}
	if code := cron("cron-test-secret"); code != 200 {
		t.Fatalf("cron: %d", code)
	}

	var outgoing []store.Order
	buyer.do("GET", "/api/orders/outgoing", nil, 200, &outgoing)
	status := map[int64]string{}
	for _, o := range outgoing {
		status[o.ID] = o.Status
	}
	if status[old.ID] != "expired" || status[fresh.ID] != "pending" {
		t.Fatalf("statuses = %v, want old expired and fresh pending", status)
	}
	// The item is still for sale and the buyer can ask again.
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", listing.ID), map[string]string{}, 201, nil)
}

func TestCronDisabledWithoutSecret(t *testing.T) {
	ts := newServer(t)
	resp, err := http.Get(ts.URL + "/api/cron/expire-orders")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("status = %d, want 404 when no CRON_SECRET is set", resp.StatusCode)
	}
}

func TestMigrateTwiceAtOnce(t *testing.T) {
	newServer(t) // fresh schema
	pool, err := db.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// Two servers starting together: the advisory lock makes them take turns.
	errs := make(chan error, 2)
	for range 2 {
		go func() { errs <- db.Migrate(context.Background(), pool) }()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}

// chatSetup makes a seller, a buyer with a purchase request, and an outsider.
func chatSetup(t *testing.T, ts *httptest.Server) (seller, buyer, outsider *client, order store.Order) {
	t.Helper()
	seller = register(t, ts.URL, "mint@example.com", "Mint")
	buyer = register(t, ts.URL, "beam@example.com", "Beam")
	outsider = register(t, ts.URL, "nok@example.com", "Nok")
	var listing store.Listing
	seller.do("POST", "/api/listings", sampleListing("กีตาร์โปร่ง", 1500), 201, &listing)
	buyer.do("POST", fmt.Sprintf("/api/listings/%d/orders", listing.ID), map[string]string{"message": "สนใจครับ"}, 201, &order)
	return
}

func TestChatOverREST(t *testing.T) {
	ts := newServer(t)
	seller, buyer, outsider, order := chatSetup(t, ts)
	path := fmt.Sprintf("/api/orders/%d/messages", order.ID)

	var first, second store.Message
	buyer.do("POST", path, map[string]string{"body": "ยังอยู่ไหมครับ"}, 201, &first)
	seller.do("POST", path, map[string]string{"body": "  อยู่ครับ นัดได้เลย  "}, 201, &second)
	buyer.do("POST", path, map[string]string{"body": "   "}, 400, nil)
	buyer.do("POST", path, map[string]string{"body": strings.Repeat("ก", 1001)}, 400, nil)

	var history []store.Message
	seller.do("GET", path, nil, 200, &history)
	if len(history) != 2 || history[0].Body != "ยังอยู่ไหมครับ" || history[1].Body != "อยู่ครับ นัดได้เลย" || history[1].SenderName != "Mint" {
		t.Fatalf("history = %+v", history)
	}
	var newer []store.Message
	buyer.do("GET", fmt.Sprintf("%s?after=%d", path, first.ID), nil, 200, &newer)
	if len(newer) != 1 || newer[0].ID != second.ID {
		t.Fatalf("after=%d → %+v", first.ID, newer)
	}
	// Someone outside the deal can't read or write.
	outsider.do("GET", path, nil, 404, nil)
	outsider.do("POST", path, map[string]string{"body": "สวัสดี"}, 404, nil)
}

func dialChat(t *testing.T, ts *httptest.Server, c *client, orderID, after int64) (*websocket.Conn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	url := fmt.Sprintf("ws%s/api/orders/%d/ws?after=%d", strings.TrimPrefix(ts.URL, "http"), orderID, after)
	conn, _, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"talad", c.token}})
	return conn, err
}

func readMessage(t *testing.T, conn *websocket.Conn) store.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var m store.Message
	if err := wsjson.Read(ctx, conn, &m); err != nil {
		t.Fatalf("read: %v", err)
	}
	return m
}

func TestChatOverWebSocket(t *testing.T) {
	ts := newServer(t)
	seller, buyer, outsider, order := chatSetup(t, ts)
	path := fmt.Sprintf("/api/orders/%d/messages", order.ID)
	var old store.Message
	buyer.do("POST", path, map[string]string{"body": "ข้อความก่อนเชื่อมต่อ"}, 201, &old)

	buyerWS, err := dialChat(t, ts, buyer, order.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer buyerWS.CloseNow()
	if got := readMessage(t, buyerWS); got.ID != old.ID {
		t.Fatalf("history first: got %+v", got)
	}
	sellerWS, err := dialChat(t, ts, seller, order.ID, old.ID) // already has the old one
	if err != nil {
		t.Fatal(err)
	}
	defer sellerWS.CloseNow()

	// The buyer types on the socket; both sides see it live.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := wsjson.Write(ctx, buyerWS, map[string]string{"body": "ลดได้ไหมครับ"}); err != nil {
		t.Fatal(err)
	}
	for name, conn := range map[string]*websocket.Conn{"seller": sellerWS, "buyer": buyerWS} {
		if got := readMessage(t, conn); got.Body != "ลดได้ไหมครับ" || got.SenderName != "Beam" {
			t.Fatalf("%s got %+v", name, got)
		}
	}
	// A message sent over REST (another server copy, or the polling fallback) arrives too.
	seller.do("POST", path, map[string]string{"body": "1400 ได้ครับ"}, 201, nil)
	if got := readMessage(t, buyerWS); got.Body != "1400 ได้ครับ" {
		t.Fatalf("buyer got %+v", got)
	}

	// No token, or not part of the deal: refused.
	if _, err := dialChat(t, ts, &client{token: "not-a-token"}, order.ID, 0); err == nil {
		t.Fatal("bad token should be refused")
	}
	if _, err := dialChat(t, ts, outsider, order.ID, 0); err == nil {
		t.Fatal("outsider should be refused")
	}

	// When everyone leaves, the LISTEN connection is closed again.
	buyerWS.Close(websocket.StatusNormalClosure, "")
	sellerWS.Close(websocket.StatusNormalClosure, "")
	pool, err := db.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var listening int
		_ = pool.QueryRow(context.Background(),
			`SELECT count(*) FROM pg_stat_activity WHERE query = 'LISTEN talad_chat' AND datname = current_database()`).Scan(&listening)
		if listening == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d LISTEN connection(s) still open after everyone left", listening)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
