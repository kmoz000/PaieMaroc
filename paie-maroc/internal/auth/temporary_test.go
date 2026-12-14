package auth

import "testing"

func TestTemporaryPasswordIsStrongAndHashable(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		password, err := GenerateTemporaryPassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(password) != 19 || seen[password] {
			t.Fatalf("password %q (len %d, repeated %v)", password, len(password), seen[password])
		}
		seen[password] = true
	}
	password, _ := GenerateTemporaryPassword()
	hash, err := HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidHash(hash) || !VerifyPassword(hash, password) {
		t.Fatal("temporary password not verifiable")
	}
	for _, bad := range []string{"", password, "$argon2id$v=19$m=999999,t=1,p=1$AAAA$BBBB", "$2a$10$abcdefghijklmnopqrstuv"} {
		if ValidHash(bad) {
			t.Fatalf("ValidHash(%q) = true", bad)
		}
	}
}

func TestValidateProfile(t *testing.T) {
	if u, d, err := ValidateProfile(" Paie.Casa ", " Paie Casablanca ", RoleManager); err != nil || u != "paie.casa" || d != "Paie Casablanca" {
		t.Fatalf("%q %q %v", u, d, err)
	}
	if _, _, err := ValidateProfile("x", "Nom", RoleAdmin); err == nil {
		t.Fatal("short username accepted")
	}
	if _, _, err := ValidateProfile("valide", "Nom", "owner"); err == nil {
		t.Fatal("unknown role accepted")
	}
}
