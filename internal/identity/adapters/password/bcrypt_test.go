package password_test

import (
	"testing"

	"admin/internal/identity/adapters/password"

	"golang.org/x/crypto/bcrypt"
)

func TestBcryptDefaultCostIs12(t *testing.T) {
	hasher := password.Bcrypt{}
	raw := "Str0ng#Pass2026"
	hashed, err := hasher.Hash(raw)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	cost, err := bcrypt.Cost([]byte(hashed))
	if err != nil {
		t.Fatalf("bcrypt.Cost() error = %v", err)
	}
	if password.DefaultCost != 12 {
		t.Fatalf("password.DefaultCost = %d, want 12", password.DefaultCost)
	}
	if cost != password.DefaultCost {
		t.Fatalf("bcrypt cost = %d, want %d", cost, password.DefaultCost)
	}
	if err := hasher.Compare(hashed, raw); err != nil {
		t.Fatalf("Compare() with matching password error = %v", err)
	}
	if err := hasher.Compare(hashed, "Wrong#Pass2026"); err == nil {
		t.Fatal("Compare() accepted wrong password")
	}
}

func TestBcryptExplicitCostOverridesDefault(t *testing.T) {
	hasher := password.Bcrypt{Cost: bcrypt.MinCost}
	raw := "Str0ng#Pass2026"
	hashed, err := hasher.Hash(raw)
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	cost, err := bcrypt.Cost([]byte(hashed))
	if err != nil {
		t.Fatalf("bcrypt.Cost() error = %v", err)
	}
	if cost != bcrypt.MinCost {
		t.Fatalf("bcrypt cost = %d, want %d", cost, bcrypt.MinCost)
	}
	if err := hasher.Compare(hashed, raw); err != nil {
		t.Fatalf("Compare() error = %v", err)
	}
}

func TestBcryptCompareAcceptsLegacyCost10Hashes(t *testing.T) {
	for _, legacy := range []string{"short1", "old pass", "Admin123"} {
		legacyHash, err := bcrypt.GenerateFromPassword([]byte(legacy), bcrypt.DefaultCost)
		if err != nil {
			t.Fatalf("GenerateFromPassword(%q) error = %v", legacy, err)
		}
		cost, err := bcrypt.Cost(legacyHash)
		if err != nil || cost != 10 {
			t.Fatalf("legacy cost = %d, err = %v, want 10", cost, err)
		}
		if err := (password.Bcrypt{}).Compare(string(legacyHash), legacy); err != nil {
			t.Fatalf("Compare() failed for legacy cost=10 password %q: %v", legacy, err)
		}
	}
}
