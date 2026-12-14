package auth

import (
	"testing"
	"time"
)

func TestPasswordHash(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !CheckPassword(h, "correct horse") || CheckPassword(h, "wrong horse") {
		t.Fatal("password check is wrong")
	}
}

func TestTokens(t *testing.T) {
	tk := Tokens{Secret: []byte("s1"), TTL: time.Hour}
	tok, err := tk.Issue(42)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := tk.Parse(tok); err != nil || id != 42 {
		t.Fatalf("got %d, %v", id, err)
	}
	if _, err := (Tokens{Secret: []byte("other")}).Parse(tok); err == nil {
		t.Fatal("token signed with another secret must fail")
	}
	expired, _ := Tokens{Secret: []byte("s1"), TTL: -time.Minute}.Issue(42)
	if _, err := tk.Parse(expired); err == nil {
		t.Fatal("expired token must fail")
	}
}
