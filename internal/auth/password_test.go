package auth

import "testing"

func TestPasswordHashRoundTrip(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyPassword(hash, "correct horse battery staple") {
		t.Fatal("valid password rejected")
	}
	if VerifyPassword(hash, "wrong") || VerifyPassword("not-a-hash", "password") {
		t.Fatal("invalid password or hash accepted")
	}
}

func TestUsernameNormalizationAndPasswordPolicy(t *testing.T) {
	name, err := NormalizeUsername("  Аня  ")
	if err != nil || name != "Аня" {
		t.Fatalf("unexpected name %q, error %v", name, err)
	}
	if _, err := NormalizeUsername("x"); err == nil {
		t.Fatal("short username accepted")
	}
	if ValidatePassword("short") == nil || ValidatePassword("long-enough") != nil {
		t.Fatal("password policy failed")
	}
}
