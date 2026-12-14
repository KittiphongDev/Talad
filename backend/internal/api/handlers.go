package api

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/KittiphongDev/talad/backend/internal/auth"
	"github.com/KittiphongDev/talad/backend/internal/imaging"
	"github.com/KittiphongDev/talad/backend/internal/store"
)

// ---------- auth ----------

type authReq struct {
	Email       string `json:"email"`
	Password    string `json:"password"`
	DisplayName string `json:"displayName"`
}

type authResp struct {
	Token string     `json:"token"`
	User  store.User `json:"user"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var req authReq
	if !decode(w, r, &req) {
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.DisplayName = strings.TrimSpace(req.DisplayName)
	if _, err := mail.ParseAddress(req.Email); err != nil {
		writeError(w, http.StatusBadRequest, "please enter a valid email")
		return
	}
	if n := utf8.RuneCountInString(req.Password); n < 8 || n > 72 {
		writeError(w, http.StatusBadRequest, "password must be 8-72 characters")
		return
	}
	if n := utf8.RuneCountInString(req.DisplayName); n < 1 || n > 40 {
		writeError(w, http.StatusBadRequest, "display name must be 1-40 characters")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	u, err := s.Store.CreateUser(r.Context(), req.Email, hash, req.DisplayName)
	if err != nil {
		s.storeError(w, err, "this email is already registered")
		return
	}
	s.issue(w, http.StatusCreated, u)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req authReq
	if !decode(w, r, &req) {
		return
	}
	u, err := s.Store.UserByEmail(r.Context(), strings.ToLower(strings.TrimSpace(req.Email)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.storeError(w, err, "")
		return
	}
	if err != nil || !auth.CheckPassword(u.PasswordHash, req.Password) {
		writeError(w, http.StatusUnauthorized, "wrong email or password")
		return
	}
	s.issue(w, http.StatusOK, u)
}

func (s *Server) issue(w http.ResponseWriter, status int, u store.User) {
	token, err := s.Tokens.Issue(u.ID)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, status, authResp{Token: token, User: u})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u, err := s.Store.UserByID(r.Context(), userID(r))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "account no longer exists")
		return
	}
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// ---------- listings ----------

// validateListing trims the input and returns a user-facing message when it is invalid.
func validateListing(in *store.ListingInput) string {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	in.ImageURL = strings.TrimSpace(in.ImageURL)
	switch {
	case utf8.RuneCountInString(in.Title) < 3 || utf8.RuneCountInString(in.Title) > 80:
		return "title must be 3-80 characters"
	case utf8.RuneCountInString(in.Description) > 2000:
		return "description is too long (max 2000 characters)"
	case in.Price < 0 || in.Price > 10_000_000:
		return "price must be between 0 and 10,000,000 baht"
	case !slices.Contains(Categories, in.Category):
		return "please choose a category"
	case !slices.Contains(Conditions, in.Condition):
		return "please choose the item condition"
	case in.ImageURL != "" && !strings.HasPrefix(in.ImageURL, "/uploads/") && !strings.HasPrefix(in.ImageURL, "https://"):
		return "image must be an uploaded file or an https link"
	}
	return ""
}

func (s *Server) listListings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ListingFilter{
		Query:    q.Get("q"),
		Category: q.Get("category"),
		Status:   q.Get("status"),
		Sort:     q.Get("sort"),
	}
	for key, dst := range map[string]**int{"minPrice": &f.MinPrice, "maxPrice": &f.MaxPrice} {
		if v := q.Get(key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				writeError(w, http.StatusBadRequest, key+" must be a whole number")
				return
			}
			*dst = &n
		}
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	if f.Offset < 0 {
		f.Offset = 0
	}
	page, err := s.Store.Listings(r.Context(), f)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) myListings(w http.ResponseWriter, r *http.Request) {
	page, err := s.Store.Listings(r.Context(), store.ListingFilter{SellerID: userID(r), Status: "all", Limit: 60})
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) getListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	l, err := s.Store.Listing(r.Context(), id)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) createListing(w http.ResponseWriter, r *http.Request) {
	var in store.ListingInput
	if !decode(w, r, &in) {
		return
	}
	if msg := validateListing(&in); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	l, err := s.Store.CreateListing(r.Context(), userID(r), in)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, l)
}

func (s *Server) updateListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.ListingInput
	if !decode(w, r, &in) {
		return
	}
	if msg := validateListing(&in); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	l, err := s.Store.UpdateListing(r.Context(), id, userID(r), in)
	if err != nil {
		s.storeError(w, err, "sold items can't be edited")
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (s *Server) deleteListing(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.Store.DeleteListing(r.Context(), id, userID(r)); err != nil {
		s.storeError(w, err, "sold items can't be deleted")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- orders ----------

func (s *Server) createOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var req struct {
		Message string `json:"message"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if utf8.RuneCountInString(req.Message) > 500 {
		writeError(w, http.StatusBadRequest, "message is too long (max 500 characters)")
		return
	}
	o, err := s.Store.CreateOrder(r.Context(), id, userID(r), req.Message)
	switch {
	case errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusBadRequest, "you can't buy your own item")
	case errors.Is(err, store.ErrDuplicate):
		writeError(w, http.StatusConflict, "you already sent a request for this item")
	case err != nil:
		s.storeError(w, err, "this item is already sold")
	default:
		writeJSON(w, http.StatusCreated, o)
	}
}

func (s *Server) incomingOrders(w http.ResponseWriter, r *http.Request) {
	s.writeOrders(w)(s.Store.OrdersForSeller(r.Context(), userID(r)))
}

func (s *Server) outgoingOrders(w http.ResponseWriter, r *http.Request) {
	s.writeOrders(w)(s.Store.OrdersForBuyer(r.Context(), userID(r)))
}

func (s *Server) writeOrders(w http.ResponseWriter) func([]store.Order, error) {
	return func(orders []store.Order, err error) {
		if err != nil {
			s.storeError(w, err, "")
			return
		}
		writeJSON(w, http.StatusOK, orders)
	}
}

func (s *Server) orderAction(action func(r *http.Request, id int64) (store.Order, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		o, err := action(r, id)
		if err != nil {
			s.storeError(w, err, "this request is no longer pending")
			return
		}
		writeJSON(w, http.StatusOK, o)
	}
}

func (s *Server) acceptOrder(w http.ResponseWriter, r *http.Request) {
	s.orderAction(func(r *http.Request, id int64) (store.Order, error) {
		return s.Store.AcceptOrder(r.Context(), id, userID(r))
	})(w, r)
}

func (s *Server) rejectOrder(w http.ResponseWriter, r *http.Request) {
	s.orderAction(func(r *http.Request, id int64) (store.Order, error) {
		return s.Store.RejectOrder(r.Context(), id, userID(r))
	})(w, r)
}

func (s *Server) cancelOrder(w http.ResponseWriter, r *http.Request) {
	s.orderAction(func(r *http.Request, id int64) (store.Order, error) {
		return s.Store.CancelOrder(r.Context(), id, userID(r))
	})(w, r)
}

// ---------- uploads ----------

var imageExt = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif"}

// maxUpload stays under the 4.5 MB request body limit of serverless hosts like Vercel.
const maxUpload = 4 << 20

const uploadTooBig = "please choose an image up to 4 MB"

func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+(64<<10))
	file, _, err := r.FormFile("image")
	if err != nil {
		writeError(w, http.StatusBadRequest, uploadTooBig)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxUpload+1))
	if err != nil || len(data) > maxUpload {
		writeError(w, http.StatusBadRequest, uploadTooBig)
		return
	}
	contentType := http.DetectContentType(data)
	ext, ok := imageExt[contentType]
	if !ok {
		writeError(w, http.StatusBadRequest, "only JPG, PNG, WEBP or GIF images are allowed")
		return
	}
	thumb, err := imaging.Thumbnail(data, imaging.ThumbSize)
	if errors.Is(err, imaging.ErrTooLarge) {
		writeError(w, http.StatusBadRequest, "image dimensions are too large")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not read this image")
		return
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	name := hex.EncodeToString(b) + ext
	if err := s.Store.SaveImage(r.Context(), name, contentType, data, thumb, userID(r)); err != nil {
		s.storeError(w, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"url": "/uploads/" + name})
}

// serveImage returns an uploaded photo, or its thumbnail with ?size=thumb. Names
// are random and never reused, so the response can be cached forever.
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("size") == "thumb" {
		s.serveThumb(w, r)
		return
	}
	contentType, data, err := s.Store.Image(r.Context(), r.PathValue("name"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) serveThumb(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	thumb, original, err := s.Store.Thumb(r.Context(), name)
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	if thumb == nil {
		// Uploaded before thumbnails existed: make one now and keep it.
		if thumb, err = imaging.Thumbnail(original, imaging.ThumbSize); err != nil {
			s.Log.Warn("thumbnail", "image", name, "err", err)
			http.Redirect(w, r, "/uploads/"+name, http.StatusFound) // fall back to the full photo
			return
		}
		if err := s.Store.SetThumb(r.Context(), name, thumb); err != nil {
			s.Log.Warn("save thumbnail", "image", name, "err", err)
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Length", strconv.Itoa(len(thumb)))
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(thumb)
}
