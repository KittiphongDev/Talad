// Package store holds all SQL access for users, listings and orders.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("already exists")
	ErrForbidden = errors.New("forbidden")
	ErrConflict  = errors.New("conflict")
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	DisplayName  string    `json:"displayName"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

type Listing struct {
	ID          int64     `json:"id"`
	SellerID    int64     `json:"sellerId"`
	SellerName  string    `json:"sellerName"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Price       int       `json:"price"`
	Category    string    `json:"category"`
	Condition   string    `json:"condition"`
	ImageURL    string    `json:"imageUrl"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

type Order struct {
	ID           int64  `json:"id"`
	ListingID    int64  `json:"listingId"`
	ListingTitle string `json:"listingTitle"`
	ListingPrice int    `json:"listingPrice"`
	ListingImage string `json:"listingImage"`
	BuyerID      int64  `json:"buyerId"`
	BuyerName    string `json:"buyerName"`
	SellerID     int64  `json:"sellerId"`
	SellerName   string `json:"sellerName"`
	Message      string `json:"message"`
	Status       string `json:"status"`
	// Contact is the other party's email; it is only filled in once the order is accepted.
	Contact   string    `json:"contact,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ---------- users ----------

func (s *Store) CreateUser(ctx context.Context, email, hash, name string) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash, display_name) VALUES ($1, $2, $3)
		 RETURNING id, email, display_name, password_hash, created_at`,
		email, hash, name).Scan(&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &u.CreatedAt)
	if isUniqueViolation(err) {
		return User{}, ErrDuplicate
	}
	return u, err
}

func (s *Store) userBy(ctx context.Context, where string, arg any) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT id, email, display_name, password_hash, created_at FROM users WHERE `+where, arg).
		Scan(&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return s.userBy(ctx, "email = $1", email)
}

func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	return s.userBy(ctx, "id = $1", id)
}

// ---------- listings ----------

const listingCols = `l.id, l.seller_id, u.display_name, l.title, l.description, l.price, l.category,
	l.condition, l.image_url, l.status, l.created_at, l.updated_at`

func scanListing(row pgx.Row) (Listing, error) {
	var l Listing
	err := row.Scan(&l.ID, &l.SellerID, &l.SellerName, &l.Title, &l.Description, &l.Price, &l.Category,
		&l.Condition, &l.ImageURL, &l.Status, &l.CreatedAt, &l.UpdatedAt)
	return l, err
}

type ListingInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Price       int    `json:"price"`
	Category    string `json:"category"`
	Condition   string `json:"condition"`
	ImageURL    string `json:"imageUrl"`
}

func (s *Store) CreateListing(ctx context.Context, sellerID int64, in ListingInput) (Listing, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO listings (seller_id, title, description, price, category, condition, image_url)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		sellerID, in.Title, in.Description, in.Price, in.Category, in.Condition, in.ImageURL).Scan(&id)
	if err != nil {
		return Listing{}, err
	}
	return s.Listing(ctx, id)
}

func (s *Store) Listing(ctx context.Context, id int64) (Listing, error) {
	l, err := scanListing(s.pool.QueryRow(ctx,
		`SELECT `+listingCols+` FROM listings l JOIN users u ON u.id = l.seller_id WHERE l.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Listing{}, ErrNotFound
	}
	return l, err
}

// UpdateListing changes a listing owned by sellerID. Sold listings cannot be edited.
func (s *Store) UpdateListing(ctx context.Context, id, sellerID int64, in ListingInput) (Listing, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE listings SET title = $3, description = $4, price = $5, category = $6, condition = $7,
		        image_url = $8, updated_at = now()
		 WHERE id = $1 AND seller_id = $2 AND status = 'available'`,
		id, sellerID, in.Title, in.Description, in.Price, in.Category, in.Condition, in.ImageURL)
	if err != nil {
		return Listing{}, err
	}
	if tag.RowsAffected() == 0 {
		return Listing{}, s.ownershipError(ctx, id, sellerID)
	}
	return s.Listing(ctx, id)
}

// DeleteListing removes an available listing owned by sellerID.
func (s *Store) DeleteListing(ctx context.Context, id, sellerID int64) error {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM listings WHERE id = $1 AND seller_id = $2 AND status = 'available'`, id, sellerID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return s.ownershipError(ctx, id, sellerID)
	}
	return nil
}

// ownershipError explains why a write on a listing touched no rows.
func (s *Store) ownershipError(ctx context.Context, id, sellerID int64) error {
	l, err := s.Listing(ctx, id)
	if err != nil {
		return err
	}
	if l.SellerID != sellerID {
		return ErrForbidden
	}
	return ErrConflict // owned but already sold
}

type ListingFilter struct {
	Query    string
	Category string
	MinPrice *int
	MaxPrice *int
	SellerID int64
	Status   string // "available" (default), "sold" or "all"
	Sort     string // "new" (default), "price_asc", "price_desc", "relevance" (needs Query)
	Limit    int
	Offset   int
}

type ListingPage struct {
	Items []Listing `json:"items"`
	Total int       `json:"total"`
}

func (s *Store) Listings(ctx context.Context, f ListingFilter) (ListingPage, error) {
	var where []string
	var args []any
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	switch f.Status {
	case "all":
	case "sold":
		add("l.status = $%d", "sold")
	default:
		add("l.status = $%d", "available")
	}
	q := strings.TrimSpace(f.Query)
	if q != "" {
		// Exact substring anywhere in the title or description, or (for 3+ letters) a
		// close match to a word in them, so "keychorn" still finds "Keychron".
		// % and _ in what the user typed are matched literally, not as wildcards.
		add("(l.title || ' ' || l.description) ILIKE '%%' || $%d || '%%'", likeEscape(q))
		if utf8.RuneCountInString(q) >= 3 {
			args = append(args, q)
			where[len(where)-1] = fmt.Sprintf("(%s OR $%d <%% (l.title || ' ' || l.description))", where[len(where)-1], len(args))
		}
	}
	if f.Category != "" {
		add("l.category = $%d", f.Category)
	}
	if f.MinPrice != nil {
		add("l.price >= $%d", *f.MinPrice)
	}
	if f.MaxPrice != nil {
		add("l.price <= $%d", *f.MaxPrice)
	}
	if f.SellerID != 0 {
		add("l.seller_id = $%d", f.SellerID)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}
	order := "l.created_at DESC, l.id DESC"
	switch f.Sort {
	case "price_asc":
		order = "l.price ASC, l.id DESC"
	case "price_desc":
		order = "l.price DESC, l.id DESC"
	}
	if f.Limit <= 0 || f.Limit > 60 {
		f.Limit = 24
	}

	var page ListingPage
	// Both queries run in one read-only transaction so SET LOCAL can apply the
	// typo threshold to them alone. (Setting it when the connection opens doesn't
	// work everywhere: Neon's proxy drops custom startup settings.)
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		// How close a word must be to count as a typo match (0 to 1). The default 0.6
		// misses most Thai typos; 0.4 catches "คียบอด" for "คีย์บอร์ด".
		if _, err := tx.Exec(ctx, `SET LOCAL pg_trgm.word_similarity_threshold = 0.4`); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM listings l `+whereSQL, args...).Scan(&page.Total); err != nil {
			return err
		}
		if f.Sort == "relevance" && q != "" {
			// Title hits first, then the closest title, then the closest anywhere, then newest.
			args = append(args, likeEscape(q), q)
			order = fmt.Sprintf(`l.title ILIKE '%%' || $%d || '%%' DESC,
				word_similarity($%[2]d, l.title) DESC,
				word_similarity($%[2]d, l.title || ' ' || l.description) DESC,
				l.created_at DESC, l.id DESC`, len(args)-1, len(args))
		}
		args = append(args, f.Limit, f.Offset)
		rows, err := tx.Query(ctx, fmt.Sprintf(
			`SELECT %s FROM listings l JOIN users u ON u.id = l.seller_id %s ORDER BY %s LIMIT $%d OFFSET $%d`,
			listingCols, whereSQL, order, len(args)-1, len(args)), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		page.Items = []Listing{}
		for rows.Next() {
			l, err := scanListing(rows)
			if err != nil {
				return err
			}
			page.Items = append(page.Items, l)
		}
		return rows.Err()
	})
	return page, err
}

// ---------- orders ----------

const orderCols = `o.id, o.listing_id, l.title, l.price, l.image_url, o.buyer_id, b.display_name,
	l.seller_id, s.display_name, o.message, o.status, o.created_at, o.updated_at, b.email, s.email`

const orderFrom = ` FROM orders o
	JOIN listings l ON l.id = o.listing_id
	JOIN users b ON b.id = o.buyer_id
	JOIN users s ON s.id = l.seller_id `

// scanOrder fills in the contact email of the party that is not viewerID, but only for accepted orders.
func scanOrder(row pgx.Row, viewerID int64) (Order, error) {
	var o Order
	var buyerEmail, sellerEmail string
	err := row.Scan(&o.ID, &o.ListingID, &o.ListingTitle, &o.ListingPrice, &o.ListingImage, &o.BuyerID,
		&o.BuyerName, &o.SellerID, &o.SellerName, &o.Message, &o.Status, &o.CreatedAt, &o.UpdatedAt,
		&buyerEmail, &sellerEmail)
	if err == nil && o.Status == "accepted" {
		if viewerID == o.BuyerID {
			o.Contact = sellerEmail
		} else {
			o.Contact = buyerEmail
		}
	}
	return o, err
}

// CreateOrder records a purchase request from buyerID for an available listing.
func (s *Store) CreateOrder(ctx context.Context, listingID, buyerID int64, message string) (Order, error) {
	l, err := s.Listing(ctx, listingID)
	if err != nil {
		return Order{}, err
	}
	if l.SellerID == buyerID {
		return Order{}, ErrForbidden
	}
	if l.Status != "available" {
		return Order{}, ErrConflict
	}
	var id int64
	err = s.pool.QueryRow(ctx,
		`INSERT INTO orders (listing_id, buyer_id, message) VALUES ($1, $2, $3) RETURNING id`,
		listingID, buyerID, message).Scan(&id)
	if isUniqueViolation(err) {
		return Order{}, ErrDuplicate
	}
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, id, buyerID)
}

func (s *Store) Order(ctx context.Context, id, viewerID int64) (Order, error) {
	o, err := scanOrder(s.pool.QueryRow(ctx, `SELECT `+orderCols+orderFrom+`WHERE o.id = $1`, id), viewerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err == nil && viewerID != o.BuyerID && viewerID != o.SellerID {
		return Order{}, ErrNotFound
	}
	return o, err
}

// OrdersForBuyer returns the requests a user has sent; OrdersForSeller the ones they have received.
func (s *Store) OrdersForBuyer(ctx context.Context, buyerID int64) ([]Order, error) {
	return s.orders(ctx, "o.buyer_id = $1", buyerID)
}

func (s *Store) OrdersForSeller(ctx context.Context, sellerID int64) ([]Order, error) {
	return s.orders(ctx, "l.seller_id = $1", sellerID)
}

func (s *Store) orders(ctx context.Context, where string, userID int64) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+orderCols+orderFrom+`WHERE `+where+` ORDER BY o.created_at DESC, o.id DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows, userID)
		if err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// AcceptOrder lets the seller accept one pending request. In one transaction the listing
// becomes sold and every other pending request for it is rejected.
func (s *Store) AcceptOrder(ctx context.Context, orderID, sellerID int64) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, err
	}
	defer tx.Rollback(ctx)

	// Lock the listing before any of its orders. Every accept for a listing queues on
	// that one row first, so two accepts can never hold locks the other one needs
	// (locking order and listing together let them deadlock).
	var listingID int64
	err = tx.QueryRow(ctx, `SELECT listing_id FROM orders WHERE id = $1`, orderID).Scan(&listingID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	var owner int64
	var listingStatus string
	if err := tx.QueryRow(ctx,
		`SELECT seller_id, status FROM listings WHERE id = $1 FOR UPDATE`, listingID).Scan(&owner, &listingStatus); err != nil {
		return Order{}, err
	}
	var orderStatus string
	err = tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&orderStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, err
	}
	if owner != sellerID {
		return Order{}, ErrNotFound
	}
	if orderStatus != "pending" || listingStatus != "available" {
		return Order{}, ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE orders SET status = 'accepted', updated_at = now() WHERE id = $1`, orderID); err != nil {
		return Order{}, err
	}
	if _, err := tx.Exec(ctx,
		`UPDATE orders SET status = 'rejected', updated_at = now()
		 WHERE listing_id = $1 AND id <> $2 AND status = 'pending'`, listingID, orderID); err != nil {
		return Order{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE listings SET status = 'sold', updated_at = now() WHERE id = $1`, listingID); err != nil {
		return Order{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Order{}, err
	}
	return s.Order(ctx, orderID, sellerID)
}

// RejectOrder (seller) and CancelOrder (buyer) close a pending request.
func (s *Store) RejectOrder(ctx context.Context, orderID, sellerID int64) (Order, error) {
	return s.closePending(ctx, orderID, sellerID,
		`UPDATE orders o SET status = 'rejected', updated_at = now() FROM listings l
		 WHERE o.id = $1 AND l.id = o.listing_id AND l.seller_id = $2 AND o.status = 'pending'`)
}

func (s *Store) CancelOrder(ctx context.Context, orderID, buyerID int64) (Order, error) {
	return s.closePending(ctx, orderID, buyerID,
		`UPDATE orders SET status = 'cancelled', updated_at = now()
		 WHERE id = $1 AND buyer_id = $2 AND status = 'pending'`)
}

func (s *Store) closePending(ctx context.Context, orderID, userID int64, sql string) (Order, error) {
	tag, err := s.pool.Exec(ctx, sql, orderID, userID)
	if err != nil {
		return Order{}, err
	}
	if tag.RowsAffected() == 0 {
		o, err := s.Order(ctx, orderID, userID)
		if err != nil {
			return Order{}, err // not visible to this user
		}
		if o.Status != "pending" {
			return Order{}, ErrConflict
		}
		return Order{}, ErrForbidden // visible, but this user has the wrong role for the action
	}
	return s.Order(ctx, orderID, userID)
}

// likeEscape makes % and _ match themselves in an ILIKE pattern.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ExpireStaleOrders marks pending requests older than maxAge as expired and
// returns how many it changed. The listing stays on sale, and the buyer may ask again.
func (s *Store) ExpireStaleOrders(ctx context.Context, maxAge time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE orders SET status = 'expired', updated_at = now()
		 WHERE status = 'pending' AND created_at < now() - make_interval(secs => $1)`,
		maxAge.Seconds())
	return tag.RowsAffected(), err
}
