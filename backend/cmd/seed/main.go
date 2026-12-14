// Command seed fills an empty database with demo users, listings and one purchase request.
// Demo accounts: mint@example.com and beam@example.com, password "password123".
package main

import (
	"context"
	"log"
	"os"

	"github.com/KittiphongDev/talad/backend/internal/auth"
	"github.com/KittiphongDev/talad/backend/internal/db"
	"github.com/KittiphongDev/talad/backend/internal/store"
)

func main() {
	ctx := context.Background()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5433/talad?sslmode=disable"
	}
	pool, err := db.Connect(ctx, url)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		log.Fatal(err)
	}
	s := store.New(pool)

	hash, _ := auth.HashPassword("password123")
	mint, err := s.CreateUser(ctx, "mint@example.com", hash, "Mint")
	if err == store.ErrDuplicate {
		log.Println("demo data already exists; nothing to do")
		return
	}
	if err != nil {
		log.Fatal(err)
	}
	beam, err := s.CreateUser(ctx, "beam@example.com", hash, "Beam")
	if err != nil {
		log.Fatal(err)
	}

	items := []struct {
		seller int64
		in     store.ListingInput
	}{
		{mint.ID, store.ListingInput{Title: "iPad Air 5 64GB สีฟ้า", Description: "ใช้เรียนมา 1 ปี มีรอยขนแมวที่ขอบนิดหน่อย แถมเคสและฟิล์ม", Price: 12900, Category: "electronics", Condition: "like_new"}},
		{mint.ID, store.ListingInput{Title: "หนังสือ Calculus Stewart 8th ed.", Description: "มีไฮไลต์บางหน้า นัดรับที่คณะวิศวะได้", Price: 450, Category: "books", Condition: "good"}},
		{beam.ID, store.ListingInput{Title: "คีย์บอร์ด Mechanical Keychron K2", Description: "สวิตช์ Brown ไฟ RGB ใช้งานปกติทุกปุ่ม", Price: 1900, Category: "electronics", Condition: "good"}},
		{beam.ID, store.ListingInput{Title: "โคมไฟตั้งโต๊ะ LED ปรับแสงได้", Price: 290, Category: "home", Condition: "like_new"}},
		{beam.ID, store.ListingInput{Title: "รองเท้าวิ่ง Nike Pegasus 40 ไซซ์ 42", Description: "ใส่วิ่งไปประมาณ 50 กม.", Price: 1800, Category: "sports", Condition: "good"}},
		{mint.ID, store.ListingInput{Title: "เสื้อเชิ้ตนิสิตจุฬาฯ ไซซ์ M (2 ตัว)", Price: 300, Category: "fashion", Condition: "good"}},
		{beam.ID, store.ListingInput{Title: "ชุด Arduino Starter Kit", Description: "มีบอร์ด UNO เซนเซอร์ครบกล่อง ใช้ทำแล็บไปครั้งเดียว", Price: 650, Category: "hobby", Condition: "like_new"}},
		{mint.ID, store.ListingInput{Title: "หม้อหุงข้าว Sharp 1 ลิตร", Description: "ย้ายหอเลยขาย ใช้ได้ปกติ", Price: 350, Category: "home", Condition: "fair"}},
	}
	var firstBeamItem int64
	for _, it := range items {
		l, err := s.CreateListing(ctx, it.seller, it.in)
		if err != nil {
			log.Fatal(err)
		}
		if it.seller == beam.ID && firstBeamItem == 0 {
			firstBeamItem = l.ID
		}
	}
	if _, err := s.CreateOrder(ctx, firstBeamItem, mint.ID, "สนใจครับ นัดรับที่สยามได้ไหม"); err != nil {
		log.Fatal(err)
	}
	log.Printf("seeded %d listings; log in as mint@example.com or beam@example.com / password123", len(items))
}
