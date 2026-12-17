package auth

import "testing"

func TestHashPasswordAndVerifyPassword(t *testing.T) {
	password := "test-password-123"

	hash, err := HashPassword(password)
	if err != nil {
		t.Fatalf("HashPassword returned an error: %v", err)
	}

	if hash == password {
		t.Fatal("password must not be stored as plaintext")
	}

	ok, err := VerifyPassword(password, hash)
	if err != nil {
		t.Fatalf("VerifyPassword returned an error: %v", err)
	}
	if !ok {
		t.Fatal("correct password should be accepted")
	}

	ok, err = VerifyPassword("wrong-password", hash)
	if err != nil {
		t.Fatalf("VerifyPassword returned an error: %v", err)
	}
	if ok {
		t.Fatal("wrong password should be rejected")
	}
}

func TestHashPasswordUsesDifferentSalts(t *testing.T) {
	password := "test-password-123"

	first, err := HashPassword(password)
	if err != nil {
		t.Fatalf("first HashPassword returned an error: %v", err)
	}

	second, err := HashPassword(password)
	if err != nil {
		t.Fatalf("second HashPassword returned an error: %v", err)
	}

	if first == second {
		t.Fatal("hashes should differ because each password uses a random salt")
	}
}

func TestHashPasswordRejectsEmptyPassword(t *testing.T) {
	_, err := HashPassword("")
	if err == nil {
		t.Fatal("empty password should be rejected")
	}
}
